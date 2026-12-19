package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// The application-layer model test: one buyer's browser session driven through the Gateway use cases over a
// simulated set of upstream services (sessWorld). The model is deliberately small: the cookie the browser holds,
// sets of what the services should hold (e-mails, carts with their distinct items, checkout sessions and their
// order, orders), and, per (route, subject, page key) triple, the answer the first keyed send got. From it the
// model predicts, for every command: the error (invalid, no session, upstream unavailable or timeout), the exact
// list of upstream hops, the status, the Replayed flag, whether the cookie is set and to what, and which server
// ids are new. Idempotency: a retry of a submit with the same page key and cookie mints the same upstream
// Idempotency-Key on every hop (and a different triple never does), gets the stored answer marked Replayed,
// and changes nothing upstream. A BFF publishes no CloudEvents: the "event" postcondition is the exact upstream
// request log.

// sessHop is one predicted upstream call: "METHOD path" and the page key of the hop ("" for a read).
type sessHop struct{ route, pk string }

// sessStored is what the model remembers of the first answer to a keyed hop.
type sessStored struct {
	status int
	body   []byte // nil when the hop's answer is not relayed as is (quick order hops)
	id     string // the id the answer minted, if any
}

// sessExpect is the predicted outcome of one use case call.
type sessExpect struct {
	err      error
	status   int
	replayed bool
	body     []byte
	set      bool
	state    composition.State
	subject  string
	hops     []sessHop
}

// sessFresh is the model's prediction for a hop the services really execute: the status, the JSON field of the
// id it mints (checked fresh), how the cookie adopts that id, and the model update to apply.
type sessFresh struct {
	status int
	mint   string
	adopt  func(s *composition.State, id string)
	apply  func(id string)
}

type sessHarness struct {
	g   *Gateway
	w   *sessWorld
	cov *modelCoverage

	cookie    composition.State
	emails    map[string]string          // registered e-mail -> shopper id
	shoppers  map[string]bool            // shopper ids
	carts     map[string]map[string]bool // cart -> distinct items taken
	sessions  map[string]string          // checkout session -> order id ("" while open)
	orders    map[string]bool            // order ids
	ids       map[string]bool            // every server id seen so far
	stored    map[string]sessStored      // triple -> first keyed answer
	keyOf     map[string]string          // triple -> upstream Idempotency-Key it minted
	tripleOf  map[string]string          // upstream Idempotency-Key -> triple
	down      error                      // armed outage: the next upstream call fails
	nKey      int
	last      func(*rapid.T, Actor) // the last submit, for retry and reuse
	lastActor Actor
	lastOrder string
}

var (
	sessEmails = []string{"ann@buyer.example", "bob@buyer.example", "cid@buyer.example"}
	sessItems  = []string{"p1", "p2", "p3", sessGoneItem}
)

const (
	sessUnknownID = "x9"
	sessCardToken = "4242424242424242"
)

func newSessHarness(cov *modelCoverage) *sessHarness {
	w := newSessWorld()
	return &sessHarness{
		g: NewGateway(w, composition.DefaultBudgets()), w: w, cov: cov,
		emails: map[string]string{}, shoppers: map[string]bool{}, carts: map[string]map[string]bool{},
		sessions: map[string]string{}, orders: map[string]bool{}, ids: map[string]bool{},
		stored: map[string]sessStored{}, keyOf: map[string]string{}, tripleOf: map[string]string{},
	}
}

// subjectOf is the documented owner part of a minted key: the shopper, else the cart, else "anonymous".
func subjectOf(s composition.State) string {
	switch {
	case s.ShopperID != "":
		return s.ShopperID
	case s.CartID != "":
		return s.CartID
	}
	return "anonymous"
}

func (h *sessHarness) actor() Actor {
	h.nKey++
	return Actor{State: h.cookie, IdempotencyKey: "pk-" + strconv.Itoa(h.nKey)}
}

func sessTriple(route, subject, pk string) string { return route + "|" + subject + "|" + pk }

// outageErr is the error the edge must report for the armed outage, and disarms it.
func (h *sessHarness) outageErr() error {
	err := h.down
	h.down = nil
	if errors.Is(err, context.DeadlineExceeded) {
		h.cov.ran("outage:timeout")
		return composition.ErrUpstreamTimeout
	}
	h.cov.ran("outage:refused")
	return composition.ErrUpstreamUnavailable
}

// refuse runs a call the edge must refuse before any upstream call, with want, changing nothing.
func (h *sessHarness) refuse(t *rapid.T, name string, want error, run func() (Outcome, error)) {
	before := h.w.logged()
	out, err := run()
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", name, err, want)
	}
	if calls := h.w.since(before); len(calls) != 0 || out.SetState || out.Reply.Status != 0 {
		t.Fatalf("%s: a refusal reached the upstream or answered: calls %v, out %+v", name, calls, out)
	}
	h.cov.ran("refused:" + name)
}

// single runs a one-hop use case: predicted from the outage, the stored answer of its triple, or fresh().
func (h *sessHarness) single(t *rapid.T, name string, a Actor, hop sessHop, fresh func() sessFresh, run func() (Outcome, error)) {
	exp := sessExpect{subject: subjectOf(a.State), hops: []sessHop{hop}, state: a.State}
	triple := sessTriple(hop.route, exp.subject, hop.pk)
	stored, isStored := h.stored[triple]
	var f sessFresh
	switch {
	case h.down != nil:
		exp.err = h.outageErr()
	case hop.pk != "" && isStored:
		exp.status, exp.replayed, exp.body = stored.status, true, stored.body
		f = h.replayed(name, triple)
	default:
		f = fresh()
		exp.status = f.status
	}
	before := h.w.logged()
	out, err := run()
	id := h.mintedID(t, name, out, f, isStored, stored)
	if exp.err == nil && f.adopt != nil && out.Reply.OK() {
		exp.set = true
		f.adopt(&exp.state, id)
	}
	h.verify(t, name, exp, out, err, h.w.since(before))
	if exp.err != nil || exp.replayed {
		return
	}
	if f.apply != nil {
		f.apply(id)
	}
	if hop.pk != "" && out.Reply.Status < 500 {
		h.stored[triple] = sessStored{status: out.Reply.Status, body: out.Reply.Body, id: id}
	}
	h.cov.ran(name + ":" + strconv.Itoa(out.Reply.Status))
}

// replayed is the prediction for a stored triple: the stored id is adopted again, nothing is applied.
func (h *sessHarness) replayed(name, triple string) sessFresh {
	h.cov.ran("replay:" + name)
	return sessFresh{adopt: sessAdopters[name]}
}

// sessAdopters says which cookie field each adopting use case sets from its answer.
var sessAdopters = map[string]func(*composition.State, string){
	"register":     func(s *composition.State, id string) { s.ShopperID = id },
	"login":        func(s *composition.State, id string) { s.ShopperID = id },
	"createCart":   func(s *composition.State, id string) { s.CartID = id },
	"openCheckout": func(s *composition.State, id string) { s.CheckoutID = id },
}

// mintedID reads the id a fresh answer minted and requires it to be new; a replay must carry the stored one.
func (h *sessHarness) mintedID(t *rapid.T, name string, out Outcome, f sessFresh, isStored bool, stored sessStored) string {
	if f.mint == "" && !isStored {
		return ""
	}
	if isStored && f.mint == "" {
		return stored.id
	}
	if !out.Reply.OK() {
		return ""
	}
	var m map[string]any
	_ = json.Unmarshal(out.Reply.Body, &m)
	id, _ := m[f.mint].(string)
	if id == "" || h.ids[id] {
		t.Fatalf("%s: answer %s carries no fresh %s", name, out.Reply.Body, f.mint)
	}
	h.ids[id] = true
	return id
}

// verify compares one use case outcome and its upstream hops with the prediction.
func (h *sessHarness) verify(t *rapid.T, name string, exp sessExpect, out Outcome, err error, calls []composition.Call) {
	if exp.err != nil {
		if !errors.Is(err, exp.err) || out.SetState || out.Reply.Status != 0 {
			t.Fatalf("%s: err = %v answered %+v, want %v and no answer", name, err, out, exp.err)
		}
	} else {
		h.verifyAnswer(t, name, exp, out, err)
	}
	h.verifyHops(t, name, exp, calls)
	if out.SetState {
		h.cookie = out.State
	}
}

func (h *sessHarness) verifyAnswer(t *rapid.T, name string, exp sessExpect, out Outcome, err error) {
	switch {
	case err != nil:
		t.Fatalf("%s: unexpected error %v", name, err)
	case out.Reply.Status != exp.status || out.Reply.Replayed != exp.replayed:
		t.Fatalf("%s: status %d replayed %v, want %d replayed %v (%s)", name, out.Reply.Status, out.Reply.Replayed, exp.status, exp.replayed, out.Reply.Body)
	case exp.body != nil && string(out.Reply.Body) != string(exp.body):
		t.Fatalf("%s: replayed body %s, want the stored %s", name, out.Reply.Body, exp.body)
	case out.SetState != exp.set || (exp.set && out.State != exp.state):
		t.Fatalf("%s: set %v state %+v, want set %v state %+v", name, out.SetState, out.State, exp.set, exp.state)
	}
}

// verifyHops checks the upstream request log: exactly the predicted hops, a read never carries a key, a
// command's key is the one its triple minted before or a key no other triple ever got.
func (h *sessHarness) verifyHops(t *rapid.T, name string, exp sessExpect, calls []composition.Call) {
	if len(calls) != len(exp.hops) {
		t.Fatalf("%s: upstream calls %v, want hops %v", name, sessRoutes(calls), exp.hops)
	}
	for i, c := range calls {
		hop := exp.hops[i]
		if c.Method+" "+c.Path != hop.route {
			t.Fatalf("%s: hop %d is %s %s, want %s", name, i, c.Method, c.Path, hop.route)
		}
		if hop.pk == "" {
			if c.IdempotencyKey != "" {
				t.Fatalf("%s: read %s carries key %q", name, hop.route, c.IdempotencyKey)
			}
			continue
		}
		h.checkKey(t, name, sessTriple(hop.route, exp.subject, hop.pk), c.IdempotencyKey)
	}
}

func (h *sessHarness) checkKey(t *rapid.T, name, triple, key string) {
	if prev, ok := h.keyOf[triple]; ok {
		if key != prev {
			t.Fatalf("%s: %s minted %q, earlier %q", name, triple, key, prev)
		}
		return
	}
	if other, taken := h.tripleOf[key]; key == "" || taken {
		t.Fatalf("%s: %s minted %q, already the key of %q", name, triple, key, other)
	}
	h.keyOf[triple], h.tripleOf[key] = key, triple
}

func sessRoutes(calls []composition.Call) []string {
	out := make([]string, 0, len(calls))
	for _, c := range calls {
		out = append(out, c.Method+" "+c.Path)
	}
	return out
}

// check is the invariant: the services hold exactly what the model says, every stored answer belongs to a
// keyed triple, and the cookie survives its own encoding with only valid ids.
func (h *sessHarness) check(t *rapid.T) {
	want := sessCounts{Shoppers: len(h.emails), Carts: len(h.carts), Sessions: len(h.sessions), Orders: len(h.orders), Stored: len(h.stored)}
	for _, items := range h.carts {
		want.Lines += len(items)
	}
	if got := h.w.counts(); got != want {
		t.Fatalf("services hold %+v, model %+v", got, want)
	}
	if got := composition.DecodeState(h.cookie.Encode()); got != h.cookie {
		t.Fatalf("cookie %+v does not survive its encoding: %+v", h.cookie, got)
	}
}

// labels are the model states the coverage twin must reach.
func (h *sessHarness) labels() []string {
	var out []string
	add := func(ok bool, s string) {
		if ok {
			out = append(out, s)
		}
	}
	add(h.shoppers[h.cookie.ShopperID], "signedIn")
	add(h.carts[h.cookie.CartID] != nil, "cartOpen")
	add(len(h.carts[h.cookie.CartID]) > 0, "cartHasLines")
	_, open := h.sessions[h.cookie.CheckoutID]
	add(open && h.sessions[h.cookie.CheckoutID] == "", "checkoutOpen")
	add(open && h.sessions[h.cookie.CheckoutID] != "", "checkoutPlaced")
	add(len(h.orders) > 0, "ordered")
	return out
}

// TestBuyerSessionModelProp: a random buyer session (register, login, me, carts, lines, quick orders, checkout,
// confirmation, order reads, retries of the last submit, its page key reused under another cookie, cookie edits and upstream outages) always matches the
// model: every answer, error, cookie update, upstream hop and Idempotency-Key, and what the services end up holding.
func TestBuyerSessionModelProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) { runBuyerSession(t, nil) })
}

// TestBuyerSessionModelPropCoverage: the session generator runs every action, reaches every outcome (replays,
// outages of both kinds, refusals, 4xx relays, totals) and every cookie state, at the default 100 checks.
// Three runs are pooled into one count, because the deepest outcomes (a confirmation replayed, an order read with
// its totals) sit five submits deep.
func TestBuyerSessionModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 3 {
		rapid.Check(t, func(t *rapid.T) { runBuyerSession(t, cov) })
	}
	t.Logf("outcomes %v", cov.actions)
	cov.require(t, "signedIn", "cartOpen", "cartHasLines", "checkoutOpen", "checkoutPlaced", "ordered")
}

func runBuyerSession(t *rapid.T, cov *modelCoverage) {
	h := newSessHarness(cov)
	actions := map[string]func(*rapid.T){
		"register": h.register, "login": h.login, "me": h.me, "me2": h.me, "createCart": h.createCart, "addLine": h.addLine,
		"quickOrder": h.quickOrder, "quickOrder2": h.quickOrder, "openCheckout": h.openCheckout, "confirm": h.confirm, "getOrder": h.getOrder,
		"retry": h.retry, "reuse": h.reuse, "outage": h.outage, "tamper": h.tamper, "advance": h.advance, "advance2": h.advance,
	}
	if cov == nil {
		t.Repeat(withInvariant(actions, h.check))
		return
	}
	cov.repeat(t, actions, h.check, h.labels)
	for _, outcome := range sessRequiredOutcomes {
		cov.declare(outcome)
	}
}

// sessRequiredOutcomes are the outcomes the coverage twin must see at least once.
var sessRequiredOutcomes = []string{
	"register:201", "register:409", "login:200", "login:404", "me:200", "me:404", "createCart:201",
	"addLine:201", "addLine:404", "addLine:422", "openCheckout:201", "openCheckout:409",
	"confirm:201", "confirm:404", "confirm:409", "replay:register", "replay:createCart", "replay:confirm",
	"replay:quickOrder", "quick:opened", "quick:rejected", "quick:added", "order:totals", "order:noTotals",
	"order:404", "outage:refused", "outage:timeout", "refused:addLine", "refused:quickOrder",
	"refused:openCheckout", "refused:confirm", "refused:getOrder", "refused:me", "refused:login",
	"reuse:sameOwner", "reuse:otherOwner",
}

func withInvariant(actions map[string]func(*rapid.T), check func(*rapid.T)) map[string]func(*rapid.T) {
	out := make(map[string]func(*rapid.T), len(actions)+1)
	for k, v := range actions {
		out[k] = v
	}
	out[""] = check
	return out
}
