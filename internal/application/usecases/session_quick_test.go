package usecases

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"

	"pgregory.net/rapid"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// The quick-order and advance actions of the buyer session model.

// drawQuickLines draws a quick-order form: 1..3 distinct items with boundary quantities, or (one in four) a
// form the edge refuses: no lines, a quantity of 0 or 100, a repeated item.
func drawQuickLines(t *rapid.T) (lines []estimateItem, valid bool) {
	n := rapid.IntRange(1, 3).Draw(t, "lines")
	for _, i := range rapid.Permutation([]int{0, 1, 2, 3}).Draw(t, "items")[:n] {
		lines = append(lines, estimateItem{CatalogItemID: sessItems[i], Quantity: rapid.SampledFrom([]int{1, 7, 99}).Draw(t, "qty")})
	}
	switch rapid.IntRange(0, 7).Draw(t, "fault") {
	case 0:
		return nil, false
	case 1:
		lines[0].Quantity = rapid.SampledFrom([]int{0, 100}).Draw(t, "badQty")
		return lines, false
	case 2:
		return append(lines, lines[0]), false
	}
	return lines, true
}

func (h *sessHarness) quickOrder(t *rapid.T) {
	lines, valid := drawQuickLines(t)
	body, _ := json.Marshal(map[string]any{"lines": lines})
	h.submit(t, h.actor(), func(t *rapid.T, a Actor) {
		if !valid {
			h.refuse(t, "quickOrder", composition.ErrInvalid, func() (Outcome, error) { return h.g.QuickOrder(context.Background(), a, body) })
			return
		}
		h.doQuick(t, a, lines, body)
	})
}

// doQuick predicts a quick order: the cookie's cart or a new one (hop key page-key.cart), then one line command
// per line in order (hop key page-key.<n>), each sorted into added or rejected with its own status.
func (h *sessHarness) doQuick(t *rapid.T, a Actor, lines []estimateItem, body []byte) {
	exp := sessExpect{subject: subjectOf(a.State), state: a.State, status: 200}
	opened := a.State.CartID == ""
	first := sessHop{"POST /carts", a.IdempotencyKey + ".cart"}
	if !opened {
		first = sessHop{"POST /carts/" + a.State.CartID + "/lines", a.IdempotencyKey + ".0"}
	}
	if h.down != nil {
		exp.err, exp.hops = h.outageErr(), []sessHop{first}
	}
	before := h.w.logged()
	out, err := h.g.QuickOrder(context.Background(), a, body)
	if exp.err != nil {
		h.verify(t, "quickOrder", exp, out, err, h.w.since(before))
		return
	}
	var ans quickOrderAnswer
	_ = json.Unmarshal(out.Reply.Body, &ans)
	cart, replays := a.State.CartID, 0
	if opened {
		cart, replays = h.quickCart(t, first, exp.subject, ans.CartID)
		exp.hops, exp.set, exp.state.CartID = append(exp.hops, first), true, cart
	}
	want, apply, lineReplays := h.quickLines(cart, a, exp.subject, lines)
	exp.hops = append(exp.hops, want.hops...)
	h.verify(t, "quickOrder", exp, out, err, h.w.since(before))
	want.answer.CartID = cart
	if !reflect.DeepEqual(ans, want.answer) {
		t.Fatalf("quick order answered %s, want %+v", out.Reply.Body, want.answer)
	}
	for _, f := range apply {
		f()
	}
	h.quickCoverage(opened, replays+lineReplays, ans)
}

// quickCart predicts the cart hop of a quick order without a cart: a stored triple replays its cart id, a
// fresh one must mint a new id, which the model then holds as an empty cart.
func (h *sessHarness) quickCart(t *rapid.T, hop sessHop, subject, got string) (cart string, replays int) {
	triple := sessTriple(hop.route, subject, hop.pk)
	if s, ok := h.stored[triple]; ok {
		if got != s.id {
			t.Fatalf("a replayed quick order opened cart %q, the first send %q", got, s.id)
		}
		return got, 1
	}
	if !composition.ValidID(got) || h.ids[got] {
		t.Fatalf("quick order opened no fresh cart: %q", got)
	}
	h.ids[got], h.carts[got] = true, map[string]bool{}
	h.stored[triple] = sessStored{status: 201, id: got}
	return got, 0
}

type quickWant struct {
	hops   []sessHop
	answer quickOrderAnswer
}

// quickLines predicts every line hop and the answer; the returned funcs apply the fresh lines to the model.
func (h *sessHarness) quickLines(cart string, a Actor, subject string, lines []estimateItem) (quickWant, []func(), int) {
	w := quickWant{answer: quickOrderAnswer{Added: []quickOrderLine{}, Rejected: []quickOrderRejected{}}}
	var apply []func()
	replays := 0
	for i, l := range lines {
		hop := sessHop{"POST /carts/" + cart + "/lines", a.IdempotencyKey + "." + strconv.Itoa(i)}
		w.hops = append(w.hops, hop)
		triple := sessTriple(hop.route, subject, hop.pk)
		var status int
		if s, ok := h.stored[triple]; ok {
			status, replays = s.status, replays+1
		} else {
			f := h.lineFresh(cart, l.CatalogItemID)
			status = f.status
			apply = append(apply, func() { h.stored[triple] = sessStored{status: f.status} })
			if f.apply != nil {
				apply = append(apply, func() { f.apply("") })
			}
		}
		if status == 201 {
			w.answer.Added = append(w.answer.Added, quickOrderLine(l))
			continue
		}
		problem := sessProblem(status, map[int]string{404: "cart-not-found", 422: "item-not-purchasable"}[status]).Body
		w.answer.Rejected = append(w.answer.Rejected, quickOrderRejected{CatalogItemID: l.CatalogItemID, Quantity: l.Quantity, Status: status, Problem: problem})
	}
	return w, apply, replays
}

func (h *sessHarness) quickCoverage(opened bool, replays int, ans quickOrderAnswer) {
	if opened {
		h.cov.ran("quick:opened")
	}
	if replays > 0 {
		h.cov.ran("replay:quickOrder")
	}
	if len(ans.Rejected) > 0 {
		h.cov.ran("quick:rejected")
	}
	if len(ans.Added) > 0 {
		h.cov.ran("quick:added")
	}
}

// advance runs the next happy-path submit of the session, through the same checked actions, so the deep states
// (a placed order read with its totals, a confirmation replayed) are reached at the default 100 checks.
func (h *sessHarness) advance(t *rapid.T) {
	c := h.cookie
	order, hasSession := h.sessions[c.CheckoutID]
	switch {
	case !h.shoppers[c.ShopperID]:
		h.signIn(t)
	case h.carts[c.CartID] == nil:
		h.createCart(t)
	case len(h.carts[c.CartID]) == 0:
		h.addLineTo(t, c.CartID, "p1", 2)
	case !hasSession:
		h.openCheckoutAt(t, "a1")
	case order == "":
		h.confirmWith(t, c.CheckoutID, "tok_live_1")
	case rapid.IntRange(0, 2).Draw(t, "reread") > 0:
		h.getOrderOf(t, order)
	default:
		h.openCheckoutAt(t, "a1")
	}
}

// signIn registers an e-mail nobody holds yet, or logs in with a registered one.
func (h *sessHarness) signIn(t *rapid.T) {
	for _, e := range sessEmails {
		if _, ok := h.emails[e]; !ok && rapid.Bool().Draw(t, "register") {
			h.registerAs(t, e)
			return
		}
	}
	for _, e := range sessEmails {
		if _, ok := h.emails[e]; ok {
			h.loginAs(t, e)
			return
		}
	}
	h.registerAs(t, sessEmails[0])
}
