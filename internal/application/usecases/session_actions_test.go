package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"

	"pgregory.net/rapid"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// The actions of the buyer session model (session_model_prop_test.go). Every submit goes through submit, which
// keeps it as h.last with the actor it was sent as: retry re-sends it with the same cookie, page key and body,
// reuse re-sends the same page key and body under the CURRENT cookie. The prediction is made at call time from
// what the earlier sends left.

func (h *sessHarness) submit(t *rapid.T, a Actor, do func(*rapid.T, Actor)) {
	h.last, h.lastActor = do, a
	do(t, a)
}

func (h *sessHarness) register(t *rapid.T) {
	h.registerAs(t, rapid.SampledFrom(sessEmails).Draw(t, "email"))
}

func (h *sessHarness) registerAs(t *rapid.T, email string) {
	h.submit(t, h.actor(), func(t *rapid.T, a Actor) { h.doRegister(t, a, email) })
}

func (h *sessHarness) doRegister(t *rapid.T, a Actor, email string) {
	body := []byte(`{"email":"` + email + `"}`)
	h.single(t, "register", a, sessHop{"POST /shoppers", a.IdempotencyKey}, func() sessFresh {
		if _, dup := h.emails[email]; dup {
			return sessFresh{status: 409}
		}
		return sessFresh{status: 201, mint: "shopperId", adopt: sessAdopters["register"], apply: func(id string) {
			h.emails[email], h.shoppers[id] = id, true
		}}
	}, func() (Outcome, error) { return h.g.RegisterShopper(context.Background(), a, body) })
}

func (h *sessHarness) login(t *rapid.T) {
	h.loginAs(t, rapid.SampledFrom(append([]string{"", "zed@buyer.example"}, sessEmails...)).Draw(t, "email"))
}

func (h *sessHarness) loginAs(t *rapid.T, email string) {
	a := h.actor()
	body := []byte(`{"email":"` + email + `"}`)
	run := func() (Outcome, error) { return h.g.Login(context.Background(), a, body) }
	if email == "" {
		h.refuse(t, "login", composition.ErrInvalid, run)
		return
	}
	h.single(t, "login", a, sessHop{"GET /shoppers", ""}, func() sessFresh {
		id, ok := h.emails[email]
		if !ok {
			return sessFresh{status: 404}
		}
		return sessFresh{status: 200, adopt: func(s *composition.State, _ string) { s.ShopperID = id }}
	}, run)
	if q := h.w.since(h.w.logged() - 1); len(q) == 1 && q[0].Query.Get("email") != email {
		t.Fatalf("login looked up %v, want the e-mail %q", q[0].Query, email)
	}
}

func (h *sessHarness) me(t *rapid.T) {
	a := h.actor()
	run := func() (Outcome, error) { return h.g.Me(context.Background(), a) }
	if a.State.ShopperID == "" {
		h.refuse(t, "me", composition.ErrNoSession, run)
		return
	}
	h.single(t, "me", a, sessHop{"GET /shoppers/" + a.State.ShopperID, ""}, func() sessFresh {
		if h.shoppers[a.State.ShopperID] {
			return sessFresh{status: 200}
		}
		return sessFresh{status: 404}
	}, run)
}

func (h *sessHarness) createCart(t *rapid.T) {
	h.submit(t, h.actor(), h.doCreateCart)
}

func (h *sessHarness) doCreateCart(t *rapid.T, a Actor) {
	h.single(t, "createCart", a, sessHop{"POST /carts", a.IdempotencyKey}, func() sessFresh {
		return sessFresh{status: 201, mint: "cartId", adopt: sessAdopters["createCart"], apply: func(id string) {
			h.carts[id] = map[string]bool{}
		}}
	}, func() (Outcome, error) { return h.g.CreateCart(context.Background(), a, nil) })
	if calls := h.w.since(h.w.logged() - 1); len(calls) == 1 {
		h.checkCartBody(t, a, calls[0].Body)
	}
}

// checkCartBody: an empty body adopts the cookie's shopper, so a signed-in cart is owned.
func (h *sessHarness) checkCartBody(t *rapid.T, a Actor, body []byte) {
	want := `{}`
	if a.State.ShopperID != "" {
		want = `{"shopperId":"` + a.State.ShopperID + `"}`
	}
	if string(body) != want {
		t.Fatalf("createCart sent %s, want %s", body, want)
	}
}

// pickID draws the id a command names: the one the model holds (when there is one), an unknown valid id,
// or a malformed one.
func pickID(t *rapid.T, held, malformed, label string) string {
	choices := []string{sessUnknownID, malformed}
	if held != "" {
		choices = append(choices, held, held, held)
	}
	return rapid.SampledFrom(choices).Draw(t, label)
}

func (h *sessHarness) addLine(t *rapid.T) {
	cart := pickID(t, h.cookie.CartID, "c/1", "cart")
	h.addLineTo(t, cart, rapid.SampledFrom(sessItems).Draw(t, "item"), rapid.IntRange(1, 99).Draw(t, "qty"))
}

func (h *sessHarness) addLineTo(t *rapid.T, cart, item string, qty int) {
	h.submit(t, h.actor(), func(t *rapid.T, a Actor) { h.doAddLine(t, a, cart, item, qty) })
}

func (h *sessHarness) doAddLine(t *rapid.T, a Actor, cart, item string, qty int) {
	body := []byte(`{"catalogItemId":"` + item + `","quantity":` + strconv.Itoa(qty) + `}`)
	run := func() (Outcome, error) { return h.g.AddLine(context.Background(), a, cart, body) }
	if cart == "c/1" {
		h.refuse(t, "addLine", composition.ErrInvalid, run)
		return
	}
	h.single(t, "addLine", a, sessHop{"POST /carts/" + cart + "/lines", a.IdempotencyKey}, func() sessFresh {
		return h.lineFresh(cart, item)
	}, run)
}

// lineFresh: an unknown cart is 404, an item no longer sold 422, otherwise the cart takes the line.
func (h *sessHarness) lineFresh(cart, item string) sessFresh {
	items, ok := h.carts[cart]
	switch {
	case !ok:
		return sessFresh{status: 404}
	case item == sessGoneItem:
		return sessFresh{status: 422}
	}
	return sessFresh{status: 201, apply: func(string) { items[item] = true }}
}

func (h *sessHarness) openCheckout(t *rapid.T) {
	h.openCheckoutAt(t, rapid.SampledFrom([]string{"a1", "a1", "a1", "a/1", ""}).Draw(t, "address"))
}

func (h *sessHarness) openCheckoutAt(t *rapid.T, address string) {
	h.submit(t, h.actor(), func(t *rapid.T, a Actor) { h.doOpenCheckout(t, a, address) })
}

// doOpenCheckout: no shopper is no session (also for an empty body), a missing cart or a missing or malformed
// address is invalid; the checkout service refuses a cart without lines (409). address "" sends no body.
func (h *sessHarness) doOpenCheckout(t *rapid.T, a Actor, address string) {
	var body []byte
	if address != "" {
		body = []byte(`{"shipToAddressId":"` + address + `"}`)
	}
	run := func() (Outcome, error) { return h.g.OpenCheckout(context.Background(), a, body) }
	switch {
	case a.State.ShopperID == "":
		h.refuse(t, "openCheckout", composition.ErrNoSession, run)
		return
	case a.State.CartID == "" || address == "a/1" || address == "":
		h.refuse(t, "openCheckout", composition.ErrInvalid, run)
		return
	}
	h.single(t, "openCheckout", a, sessHop{"POST /checkout-sessions", a.IdempotencyKey}, func() sessFresh {
		if len(h.carts[a.State.CartID]) == 0 {
			return sessFresh{status: 409}
		}
		return sessFresh{status: 201, mint: "sessionId", adopt: sessAdopters["openCheckout"], apply: func(id string) {
			h.sessions[id] = ""
		}}
	}, run)
}

func (h *sessHarness) confirm(t *rapid.T) {
	id := pickID(t, h.cookie.CheckoutID, "k/1", "checkout")
	h.confirmWith(t, id, rapid.SampledFrom([]string{"tok_live_1", "tok_live_1", sessCardToken}).Draw(t, "token"))
}

func (h *sessHarness) confirmWith(t *rapid.T, id, token string) {
	h.submit(t, h.actor(), func(t *rapid.T, a Actor) { h.doConfirm(t, a, id, token) })
}

// doConfirm: a malformed id or a card number as the token never leaves the BFF; the checkout service answers
// an unknown session 404 and an already placed one 409, and places the order otherwise.
func (h *sessHarness) doConfirm(t *rapid.T, a Actor, id, token string) {
	body := []byte(`{"paymentMethodToken":"` + token + `"}`)
	run := func() (Outcome, error) { return h.g.ConfirmCheckout(context.Background(), a, id, body) }
	if id == "k/1" || token == sessCardToken {
		h.refuse(t, "confirm", composition.ErrInvalid, run)
		return
	}
	h.single(t, "confirm", a, sessHop{"POST /checkout-sessions/" + id + "/confirmations", a.IdempotencyKey}, func() sessFresh {
		order, ok := h.sessions[id]
		switch {
		case !ok:
			return sessFresh{status: 404}
		case order != "":
			return sessFresh{status: 409}
		}
		return sessFresh{status: 201, mint: "orderId", apply: func(oid string) {
			h.sessions[id], h.orders[oid], h.lastOrder = oid, true, oid
		}}
	}, run)
}

func (h *sessHarness) getOrder(t *rapid.T) {
	h.getOrderOf(t, pickID(t, h.lastOrder, "o/1", "order"))
}

// getOrderOf: the order is required (404 relayed), tracking always joins for a known order, and the totals
// join exactly when the cookie's checkout session placed this order.
func (h *sessHarness) getOrderOf(t *rapid.T, id string) {
	a := h.actor()
	run := func() (Outcome, error) { return h.g.GetOrder(context.Background(), a, id) }
	if id == "o/1" {
		h.refuse(t, "getOrder", composition.ErrInvalid, run)
		return
	}
	exp := sessExpect{subject: subjectOf(a.State), state: a.State, hops: []sessHop{{"GET /orders/" + id, ""}}}
	totals := false
	switch {
	case h.down != nil:
		exp.err = h.outageErr()
	case !h.orders[id]:
		exp.status = 404
	default:
		exp.status = 200
		exp.hops = append(exp.hops, sessHop{"GET /orders/" + id + "/tracking", ""})
		if ck := a.State.CheckoutID; ck != "" {
			exp.hops = append(exp.hops, sessHop{"GET /checkout-sessions/" + ck, ""})
			totals = h.sessions[ck] == id
		}
	}
	before := h.w.logged()
	out, err := run()
	h.verify(t, "getOrder", exp, out, err, h.w.since(before))
	if exp.status == 200 {
		h.checkOrderDoc(t, out.Reply.Body, id, a.State.CheckoutID, totals)
	} else if exp.err == nil {
		h.cov.ran("order:404")
	}
}

func (h *sessHarness) checkOrderDoc(t *rapid.T, body []byte, id, checkout string, totals bool) {
	var doc struct {
		OrderID  string          `json:"orderId"`
		Tracking json.RawMessage `json:"tracking"`
		Totals   *struct {
			CheckoutID string `json:"checkoutId"`
		} `json:"totals"`
	}
	if err := json.Unmarshal(body, &doc); err != nil || doc.OrderID != id || doc.Tracking == nil {
		t.Fatalf("order document %s lacks the order %s or its tracking", body, id)
	}
	if (doc.Totals != nil) != totals || (totals && doc.Totals.CheckoutID != checkout) {
		t.Fatalf("order %s with cookie checkout %q: totals %+v, want present=%v", id, checkout, doc.Totals, totals)
	}
	if totals {
		h.cov.ran("order:totals")
	} else {
		h.cov.ran("order:noTotals")
	}
}

// retry re-sends the last submit exactly (cookie, page key, body), as a browser does after a lost answer.
func (h *sessHarness) retry(t *rapid.T) {
	if h.last == nil {
		h.advance(t)
		return
	}
	h.last(t, h.lastActor)
}

// reuse re-sends the last submit's page key and body under the cookie the browser holds NOW (another tab, a
// sign-in in between): the same owner replays, another owner (shopper, else cart) is a new command upstream.
func (h *sessHarness) reuse(t *rapid.T) {
	if h.last == nil {
		h.advance(t)
		return
	}
	a := Actor{State: h.cookie, IdempotencyKey: h.lastActor.IdempotencyKey}
	if subjectOf(a.State) == subjectOf(h.lastActor.State) {
		h.cov.ran("reuse:sameOwner")
	} else {
		h.cov.ran("reuse:otherOwner")
	}
	h.last(t, a)
}

// outage arms one transport failure (refused connection or the route budget expiring) for the next upstream
// call, runs one use case, and disarms it whether or not that use case reached the upstream.
func (h *sessHarness) outage(t *rapid.T) {
	h.down = errors.New("connection refused")
	if rapid.Bool().Draw(t, "timeout") {
		h.down = context.DeadlineExceeded
	}
	h.w.mu.Lock()
	h.w.down = h.down
	h.w.mu.Unlock()
	pick := rapid.SampledFrom([]func(*rapid.T){h.register, h.login, h.me, h.createCart, h.addLine, h.quickOrder,
		h.openCheckout, h.confirm, h.getOrder, h.advance}).Draw(t, "under outage")
	pick(t)
	h.w.mu.Lock()
	armed := h.w.down != nil
	h.w.down = nil
	h.w.mu.Unlock()
	if armed != (h.down != nil) {
		t.Fatalf("outage still armed upstream %v, model %v: the model and the use case disagree on reaching the upstream", armed, h.down != nil)
	}
	h.down = nil
}

// tamper edits the cookie as a browser (or a buyer) can: each field kept, cleared, set to an unknown valid id,
// or set to a malformed id that the cookie decoder must drop.
func (h *sessHarness) tamper(t *rapid.T) {
	edit := func(cur, label string) (raw, want string) {
		switch rapid.IntRange(0, 4).Draw(t, label) {
		case 0, 1:
			return cur, cur
		case 2:
			return "", ""
		case 3:
			return sessUnknownID, sessUnknownID
		}
		return "a/b", ""
	}
	v := url.Values{}
	var want composition.State
	for _, f := range []struct {
		key string
		cur string
		dst *string
	}{{"c", h.cookie.CartID, &want.CartID}, {"s", h.cookie.ShopperID, &want.ShopperID}, {"k", h.cookie.CheckoutID, &want.CheckoutID}} {
		raw, w := edit(f.cur, f.key)
		if raw != "" {
			v.Set(f.key, raw)
		}
		*f.dst = w
	}
	if got := composition.DecodeState(v.Encode()); got != want {
		t.Fatalf("cookie %q decoded to %+v, want %+v", v.Encode(), got, want)
	}
	h.cookie = want
}
