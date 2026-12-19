package usecases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// pbtUp is an Upstream whose answer is a function of the call; it records every call.
type pbtUp struct {
	mu    sync.Mutex
	fn    func(composition.Call) (composition.Reply, error)
	calls []composition.Call
}

func (u *pbtUp) Do(_ context.Context, c composition.Call) (composition.Reply, error) {
	u.mu.Lock()
	u.calls = append(u.calls, c)
	u.mu.Unlock()
	return u.fn(c)
}

func pbtGateway(fn func(composition.Call) (composition.Reply, error)) (*Gateway, *pbtUp) {
	up := &pbtUp{fn: fn}
	return NewGateway(up, composition.DefaultBudgets()), up
}

func pbtJSONReply(status int, body string) composition.Reply {
	return composition.Reply{Status: status, ContentType: "application/json", Body: []byte(body)}
}

func pbtFixed(r composition.Reply) func(composition.Call) (composition.Reply, error) {
	return func(composition.Call) (composition.Reply, error) { return r, nil }
}

func pbtID() *rapid.Generator[string] {
	return rapid.StringMatching(`[A-Za-z0-9][A-Za-z0-9._-]{0,20}`)
}

func pbtActor(t *rapid.T) Actor {
	st := composition.State{ShopperID: pbtID().Draw(t, "shopper")}
	if rapid.Bool().Draw(t, "hasCart") {
		st.CartID = pbtID().Draw(t, "cart")
	}
	if rapid.Bool().Draw(t, "hasCheckout") {
		st.CheckoutID = pbtID().Draw(t, "checkout")
	}
	return Actor{State: st, IdempotencyKey: rapid.OneOf(rapid.Just(""), rapid.StringMatching(`[!-~]{1,30}`)).Draw(t, "pageKey")}
}

func pbtJSON(t interface{ Fatalf(string, ...any) }, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %v: %v", v, err)
	}
	return b
}

// pbtNorm decodes JSON into a comparable tree; numbers keep their text so a 64-bit value is not rounded.
func pbtNorm(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func pbtSameJSON(t *rapid.T, got, want []byte) {
	t.Helper()
	g, err := pbtNorm(got)
	if err != nil {
		t.Fatalf("answer %q is not JSON: %v", got, err)
	}
	w, err := pbtNorm(want)
	if err != nil {
		t.Fatalf("expected %q is not JSON: %v", want, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("answer\n%s\nwant\n%s", got, want)
	}
}

// TestActorSubjectProp: the owner part of a minted key is the shopper, else the cart, else "anonymous".
func TestActorSubjectProp(t *testing.T) {
	maybe := rapid.OneOf(rapid.Just(""), pbtID())
	rapid.Check(t, func(t *rapid.T) {
		a := Actor{State: composition.State{ShopperID: maybe.Draw(t, "shopper"), CartID: maybe.Draw(t, "cart")}}
		want := "anonymous"
		if a.State.CartID != "" {
			want = a.State.CartID
		}
		if a.State.ShopperID != "" {
			want = a.State.ShopperID
		}
		if got := a.subject(); got != want {
			t.Fatalf("subject of %+v = %q, want %q", a.State, got, want)
		}
	})
}

type pbtRoute struct {
	name string
	run  func(g *Gateway, a Actor) (Outcome, error)
}

// pbtKeyless are the safe POSTs: they call upstream without the page's key.
var pbtKeyless = map[string]bool{"DeliveryEstimates": true}

// pbtRoutes is every use case that relays one upstream call and nothing else.
func pbtRoutes() []pbtRoute {
	body := func(s string) []byte { return []byte(s) }
	ctx := context.Background()
	return []pbtRoute{
		{"SearchProducts", func(g *Gateway, _ Actor) (Outcome, error) { return g.SearchProducts(ctx, url.Values{"q": {"x"}}) }},
		{"ListCategories", func(g *Gateway, _ Actor) (Outcome, error) { return g.ListCategories(ctx) }},
		{"GetProduct", func(g *Gateway, _ Actor) (Outcome, error) { return g.GetProduct(ctx, "p-1") }},
		{"CreateCart", func(g *Gateway, a Actor) (Outcome, error) { return g.CreateCart(ctx, a, body(`{"shopperId":"s"}`)) }},
		{"GetCart", func(g *Gateway, _ Actor) (Outcome, error) { return g.GetCart(ctx, "c-1") }},
		{"ListCarts", func(g *Gateway, a Actor) (Outcome, error) { return g.ListCarts(ctx, a, url.Values{}) }},
		{"AddLine", func(g *Gateway, a Actor) (Outcome, error) {
			return g.AddLine(ctx, a, "c-1", body(`{"catalogItemId":"i","quantity":1}`))
		}},
		{"SetDestination", func(g *Gateway, a Actor) (Outcome, error) { return g.SetDestination(ctx, a, "c-1", body(`{}`)) }},
		{"QuoteDelivery", func(g *Gateway, a Actor) (Outcome, error) { return g.QuoteDelivery(ctx, a, "c-1") }},
		{"SelectDelivery", func(g *Gateway, a Actor) (Outcome, error) { return g.SelectDelivery(ctx, a, "c-1", body(`{}`)) }},
		{"SetLineQuantity", func(g *Gateway, a Actor) (Outcome, error) {
			return g.SetLineQuantity(ctx, a, "c-1", "i-1", body(`{"quantity":2}`))
		}},
		{"RemoveLine", func(g *Gateway, a Actor) (Outcome, error) { return g.RemoveLine(ctx, a, "c-1", "i-1") }},
		{"OpenCheckout", func(g *Gateway, a Actor) (Outcome, error) {
			return g.OpenCheckout(ctx, a, body(`{"cartId":"c-1","shipToAddressId":"a-1"}`))
		}},
		{"GetCheckout", func(g *Gateway, _ Actor) (Outcome, error) { return g.GetCheckout(ctx, "co-1") }},
		{"ConfirmCheckout", func(g *Gateway, a Actor) (Outcome, error) {
			return g.ConfirmCheckout(ctx, a, "co-1", body(`{"paymentMethodToken":"tok_1"}`))
		}},
		{"ListOrders", func(g *Gateway, a Actor) (Outcome, error) { return g.ListOrders(ctx, a, url.Values{}) }},
		{"CancelOrder", func(g *Gateway, a Actor) (Outcome, error) {
			return g.CancelOrder(ctx, a, "o-1", body(`{"reason":"changed my mind"}`))
		}},
		{"RegisterShopper", func(g *Gateway, a Actor) (Outcome, error) {
			return g.RegisterShopper(ctx, a, body(`{"email":"a@b.c"}`))
		}},
		{"Login", func(g *Gateway, a Actor) (Outcome, error) { return g.Login(ctx, a, body(`{"email":"a@b.c"}`)) }},
		{"Me", func(g *Gateway, a Actor) (Outcome, error) { return g.Me(ctx, a) }},
		{"AddAddress", func(g *Gateway, a Actor) (Outcome, error) { return g.AddAddress(ctx, a, body(`{"line1":"x"}`)) }},
		{"DeliveryEstimates", func(g *Gateway, _ Actor) (Outcome, error) {
			return g.DeliveryEstimates(ctx, body(`{"postalPrefix":"123","items":[{"catalogItemId":"i","quantity":1}]}`))
		}},
	}
}

// TestUpstreamAnswersAreRelayedUntouchedProp: for every relaying use case the reply handed back is the upstream's
// own (status, content type, body, replay flag), whatever it holds; the call is on the allowlist, and a command
// carries the minted key of (route, subject, page key) while a read and a keyless submit carry none.
func TestUpstreamAnswersAreRelayedUntouchedProp(t *testing.T) {
	routes := pbtRoutes()
	rapid.Check(t, func(t *rapid.T) {
		route := rapid.SampledFrom(routes).Draw(t, "route")
		a := pbtActor(t)
		want := composition.Reply{
			Status:      rapid.IntRange(100, 599).Draw(t, "status"),
			ContentType: rapid.SampledFrom([]string{"", "application/json", "application/problem+json", "text/html; charset=utf-8"}).Draw(t, "contentType"),
			Body:        rapid.SliceOfN(rapid.Byte(), 0, 64).Draw(t, "body"),
			Replayed:    rapid.Bool().Draw(t, "replayed"),
		}
		g, up := pbtGateway(pbtFixed(want))
		out, err := route.run(g, a)
		if err != nil {
			t.Fatalf("%s: %v", route.name, err)
		}
		if out.Reply.Status != want.Status || out.Reply.ContentType != want.ContentType || !bytes.Equal(out.Reply.Body, want.Body) || out.Reply.Replayed != want.Replayed {
			t.Fatalf("%s altered the upstream answer:\n got %+v\nwant %+v", route.name, out.Reply, want)
		}
		if len(up.calls) != 1 || !composition.Allowed(up.calls[0]) {
			t.Fatalf("%s made %d calls: %+v", route.name, len(up.calls), up.calls)
		}
		c := up.calls[0]
		wantKey := ""
		if c.Method != "GET" && a.IdempotencyKey != "" && !pbtKeyless[route.name] {
			wantKey = composition.MintKey(c.Method+" "+c.Path, a.subject(), a.IdempotencyKey)
		}
		if c.IdempotencyKey != wantKey {
			t.Fatalf("%s %s %s sent key %q, want %q", route.name, c.Method, c.Path, c.IdempotencyKey, wantKey)
		}
	})
}

// TestQueryForwardingProp: a collection read forwards only its declared parameters, never an empty one, with the
// first value of a repeated one; the shopper defaults to the cookie's.
func TestQueryForwardingProp(t *testing.T) {
	names := []string{"q", "categoryId", "inStock", "priceMin", "priceMax", "sort", "limit", "cursor", "state", "shopperId", "evil", "after", "offset"}
	rapid.Check(t, func(t *rapid.T) {
		q := url.Values{}
		for _, n := range rapid.SliceOfNDistinct(rapid.SampledFrom(names), 0, 8, func(s string) string { return s }).Draw(t, "names") {
			q[n] = rapid.SliceOfN(rapid.OneOf(rapid.Just(""), rapid.StringMatching(`[a-z0-9]{1,5}`)), 1, 3).Draw(t, "values")
		}
		g, up := pbtGateway(pbtFixed(pbtJSONReply(200, `{}`)))

		_, _ = g.SearchProducts(context.Background(), q)
		pbtCheckForwarded(t, up.calls[0].Query, q, searchParams, "")

		a := Actor{State: composition.State{ShopperID: "cookie-shopper"}}
		for _, list := range []struct {
			run     func() (Outcome, error)
			allowed []string
		}{
			{func() (Outcome, error) { return g.ListCarts(context.Background(), a, q) }, []string{"state", "limit", "cursor"}},
			{func() (Outcome, error) { return g.ListOrders(context.Background(), a, q) }, []string{"limit", "cursor"}},
		} {
			up.calls = nil
			out, err := list.run()
			shopper := q.Get("shopperId")
			if shopper == "" {
				shopper = "cookie-shopper"
			}
			if err != nil || out.Reply.Status != 200 || len(up.calls) != 1 {
				if !composition.ValidID(shopper) && errors.Is(err, composition.ErrInvalid) || errors.Is(err, composition.ErrNoSession) {
					continue
				}
				t.Fatalf("list: %v, %d calls", err, len(up.calls))
			}
			pbtCheckForwarded(t, up.calls[0].Query, q, list.allowed, shopper)
		}
	})
}

func pbtCheckForwarded(t *rapid.T, got, in url.Values, allowed []string, shopper string) {
	t.Helper()
	want := url.Values{}
	for _, k := range allowed {
		if v := in.Get(k); v != "" {
			want.Set(k, v)
		}
	}
	if shopper != "" {
		want.Set("shopperId", shopper)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("forwarded %v from %v, want %v", got, in, want)
	}
}

// pbtPostal draws a postal prefix, valid or not, with the model's verdict.
func pbtPostal(t *rapid.T) (string, bool) {
	p := rapid.OneOf(
		rapid.StringMatching(`[A-Za-z0-9 -]{0,12}`),
		rapid.SampledFrom([]string{"", " ", "   ", "SW1A-1AA", "é1", "a_b", "12345678901", "1234567890"}),
	).Draw(t, "postalPrefix")
	ok := p != "" && len(p) <= 10 && strings.TrimSpace(p) != "" && strings.Trim(p, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 -") == ""
	return p, ok
}

// pbtItems draws the items of an estimate or quick order with the model's verdict for a quantity limit.
func pbtItems(t *rapid.T, maxQty int) ([]estimateItem, bool) {
	n := rapid.IntRange(0, 52).Draw(t, "n")
	items := make([]estimateItem, n)
	ok := n >= 1 && n <= 50
	for i := range items {
		id := fmt.Sprintf("i%d", i)
		switch rapid.IntRange(0, 40).Draw(t, "mutateID") {
		case 0:
			id = rapid.SampledFrom([]string{"", "bad id", "x/y", strings.Repeat("a", 65)}).Draw(t, "badID")
			ok = false
		case 1:
			if i > 0 {
				id, ok = items[0].CatalogItemID, false // a repeated item
			}
		}
		q := rapid.IntRange(1, maxQty).Draw(t, "qty")
		if rapid.IntRange(0, 30).Draw(t, "mutateQty") == 0 {
			q = rapid.SampledFrom([]int{0, -1, maxQty + 1, 100000}).Draw(t, "badQty")
			ok = false
		}
		items[i] = estimateItem{CatalogItemID: id, Quantity: q}
	}
	return items, ok
}

func pbtValidItems(t *rapid.T, maxQty int) []estimateItem {
	items := make([]estimateItem, rapid.IntRange(1, 20).Draw(t, "count"))
	for i := range items {
		items[i] = estimateItem{CatalogItemID: fmt.Sprintf("i%d", i), Quantity: rapid.IntRange(1, maxQty).Draw(t, "qty")}
	}
	return items
}

// TestEstimateRequestsAreMappedOrRefusedProp: a delivery estimate and a bulk quote forward exactly the validated
// postal prefix and items as the producer's request, in order; an invalid request is an ErrInvalid before any call.
func TestEstimateRequestsAreMappedOrRefusedProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		postal, postalOK := pbtPostal(t)
		items, itemsOK := pbtItems(t, maxEstimateQuantity)
		raw := pbtJSON(t, map[string]any{"postalPrefix": postal, "items": items})
		g, up := pbtGateway(pbtFixed(pbtJSONReply(200, `{"estimates":[]}`)))
		call := rapid.SampledFrom([]func() (Outcome, error){
			func() (Outcome, error) { return g.DeliveryEstimates(context.Background(), raw) },
			func() (Outcome, error) { return g.BulkQuote(context.Background(), raw) },
		}).Draw(t, "route")
		_, err := call()
		if !postalOK || !itemsOK {
			if !errors.Is(err, composition.ErrInvalid) || len(up.calls) != 0 {
				t.Fatalf("invalid request %s: err = %v, %d calls", raw, err, len(up.calls))
			}
			return
		}
		if err != nil || len(up.calls) < 1 {
			t.Fatalf("valid request %s refused: %v", raw, err)
		}
		c := up.calls[0]
		if c.Service != composition.DeliveryPromise || c.Method != "POST" || c.Path != "/delivery-estimates" {
			t.Fatalf("estimate went to %+v", c)
		}
		pbtSameJSON(t, c.Body, pbtJSON(t, map[string]any{"destinationPostalPrefix": postal, "items": items}))
	})
}

// pbtQuickOrder is one quick-order scenario: the lines, the cart service's scripted answer per line, and where the
// cart comes from.
type pbtQuickOrder struct {
	items     []estimateItem
	script    []string // ok, reject, badbody, unavailable, timeout
	hasCart   bool
	openFails bool
	actor     Actor
	raw       []byte
}

func pbtDrawQuickOrder(t *rapid.T) *pbtQuickOrder {
	kinds := []string{"ok", "ok", "reject", "badbody", "unavailable", "timeout"}
	q := &pbtQuickOrder{items: pbtValidItems(t, maxCartLineQuantity)} // refusals: TestEstimateRequestsAreMappedOrRefusedProp
	q.script = make([]string, len(q.items))
	for i := range q.script {
		q.script[i] = rapid.SampledFrom(kinds).Draw(t, "outcome")
	}
	q.hasCart = rapid.Bool().Draw(t, "hasCart")
	q.actor = Actor{IdempotencyKey: "page-key", State: composition.State{ShopperID: "sh-1"}}
	if q.hasCart {
		q.actor.State.CartID = "cart-1"
	}
	q.openFails = !q.hasCart && rapid.Bool().Draw(t, "openFails")
	q.raw = pbtJSON(t, quickOrderRequest{Lines: q.items})
	return q
}

// gateway answers the cart opening and each line from the script, in order.
func (q *pbtQuickOrder) gateway() (*Gateway, *pbtUp) {
	next := 0
	return pbtGateway(func(c composition.Call) (composition.Reply, error) {
		if c.Path == "/carts" {
			if q.openFails {
				return pbtJSONReply(503, `{"type":"x"}`), nil
			}
			return pbtJSONReply(201, `{"cartId":"cart-new"}`), nil
		}
		kind := q.script[next]
		next++
		switch kind {
		case "ok":
			return pbtJSONReply(201, `{}`), nil
		case "reject":
			return composition.Reply{Status: 422, Body: []byte(`{"type":"/problems/out-of-stock"}`)}, nil
		case "badbody":
			return composition.Reply{Status: 409, Body: []byte(`<html>`)}, nil
		case "unavailable":
			return composition.Reply{}, errors.New("connection refused")
		default:
			return composition.Reply{}, context.DeadlineExceeded
		}
	})
}

// model is the reference: lines are attempted in order; a transport failure with nothing added and no cart opened
// here ends the order with an error, otherwise that line is rejected.
func (q *pbtQuickOrder) model() (added, rejected []int, attempted int, failed bool) {
	for i, k := range q.script {
		attempted++
		switch {
		case k == "ok":
			added = append(added, i)
		case k == "reject" || k == "badbody":
			rejected = append(rejected, i)
		case len(added) == 0 && q.hasCart:
			return added, rejected, attempted, true
		default:
			rejected = append(rejected, i)
		}
	}
	return added, rejected, attempted, false
}

func checkQuickOrderPartitionsEveryLine(t *rapid.T) {
	q := pbtDrawQuickOrder(t)
	g, up := q.gateway()
	out, err := g.QuickOrder(context.Background(), q.actor, q.raw)
	opened := !q.hasCart
	if q.openFails {
		if err != nil || out.Reply.Status != 503 || out.SetState || len(up.calls) != 1 {
			t.Fatalf("a refused cart opening must be relayed alone: %+v %v, %d calls", out.Reply, err, len(up.calls))
		}
		return
	}
	added, rejected, attempted, failed := q.model()
	lineCalls := up.calls
	if opened {
		lineCalls = up.calls[1:]
	}
	if len(lineCalls) != attempted {
		t.Fatalf("%d line calls for %d attempted lines (script %v)", len(lineCalls), attempted, q.script)
	}
	if failed {
		if err == nil || out.SetState {
			t.Fatalf("expected an edge failure for script %v, got %+v", q.script, out.Reply)
		}
		return
	}
	if err != nil {
		t.Fatalf("script %v: %v", q.script, err)
	}
	q.checkAnswer(t, out, added, rejected, opened)
	q.checkKeys(t, lineCalls, opened)
}

func (q *pbtQuickOrder) checkAnswer(t *rapid.T, out Outcome, added, rejected []int, opened bool) {
	var ans quickOrderAnswer
	if json.Unmarshal(out.Reply.Body, &ans) != nil || ans.Added == nil || ans.Rejected == nil {
		t.Fatalf("answer %s has null lists", out.Reply.Body)
	}
	if len(ans.Added) != len(added) || len(ans.Rejected) != len(rejected) {
		t.Fatalf("script %v: added %d rejected %d, want %d and %d", q.script, len(ans.Added), len(ans.Rejected), len(added), len(rejected))
	}
	for j, i := range added {
		if ans.Added[j] != quickOrderLine(q.items[i]) {
			t.Fatalf("added[%d] = %+v, want line %d %+v", j, ans.Added[j], i, q.items[i])
		}
	}
	for j, i := range rejected {
		q.checkRejection(t, ans.Rejected[j], i)
	}
	wantCart := q.actor.State.CartID
	if opened {
		wantCart = "cart-new"
	}
	if ans.CartID != wantCart || out.SetState != opened || (opened && out.State.CartID != "cart-new") {
		t.Fatalf("cart %q setState %v state %+v, want %q opened=%v", ans.CartID, out.SetState, out.State, wantCart, opened)
	}
}

func (q *pbtQuickOrder) checkRejection(t *rapid.T, r quickOrderRejected, i int) {
	status := map[string]int{"reject": 422, "badbody": 409, "unavailable": 503, "timeout": 504}
	if r.CatalogItemID != q.items[i].CatalogItemID || r.Quantity != q.items[i].Quantity || r.Status != status[q.script[i]] || (q.script[i] == "reject") != (len(r.Problem) > 0) {
		t.Fatalf("rejected = %+v for line %d (%s)", r, i, q.script[i])
	}
}

// checkKeys: each line's upstream key is minted from the page key and the line's position, so they are distinct and a
// retry of the same submit sends the very same keys.
func (q *pbtQuickOrder) checkKeys(t *rapid.T, lineCalls []composition.Call, opened bool) {
	seen := map[string]bool{}
	for i, c := range lineCalls {
		if c.Method != "POST" || c.IdempotencyKey == "" || seen[c.IdempotencyKey] {
			t.Fatalf("line call %d = %+v (key reused or missing)", i, c)
		}
		seen[c.IdempotencyKey] = true
		if want := composition.MintKey("POST "+c.Path, "sh-1", fmt.Sprintf("page-key.%d", i)); c.IdempotencyKey != want {
			t.Fatalf("line %d key %q, want %q", i, c.IdempotencyKey, want)
		}
	}
	g2, up2 := q.gateway()
	if _, err := g2.QuickOrder(context.Background(), q.actor, q.raw); err != nil {
		t.Fatalf("retry: %v", err)
	}
	retry := up2.calls
	if opened {
		retry = retry[1:]
	}
	for i := range min(len(retry), len(lineCalls)) {
		if retry[i].IdempotencyKey != lineCalls[i].IdempotencyKey {
			t.Fatalf("retry minted another key for line %d", i)
		}
	}
}

// TestQuickOrderPartitionsEveryLineProp: a quick order relays one cart command per line in request order and
// sorts each line into added or rejected exactly once, whatever the cart service answers: a refusal keeps its
// status and its problem body (only when it is JSON), a transport failure after the first accepted line is a
// rejected 503/504, and an error is returned only while nothing was added and the cart was not opened here. The
// upstream key of each line is distinct and the same on a retry; the cookie is set exactly when the cart was opened.
func TestQuickOrderPartitionsEveryLineProp(t *testing.T) {
	rapid.Check(t, checkQuickOrderPartitionsEveryLine)
}

// pbtAdopt is a use case that remembers an id of the upstream answer in the cookie state.
type pbtAdopt struct {
	name  string
	field string
	run   func(g *Gateway, a Actor) (Outcome, error)
	get   func(composition.State) string
}

// TestStateAdoptionOnlyTakesValidIDsProp: a use case that remembers an id from the upstream answer sets the state
// exactly when the answer is a success carrying a valid id there; it keeps every other field of the state and
// relays the answer itself unchanged.
func TestStateAdoptionOnlyTakesValidIDsProp(t *testing.T) {
	ctx := context.Background()
	routes := []pbtAdopt{
		{"CreateCart", "cartId", func(g *Gateway, a Actor) (Outcome, error) { return g.CreateCart(ctx, a, []byte(`{}`)) }, func(s composition.State) string { return s.CartID }},
		{"OpenCheckout", "sessionId", func(g *Gateway, a Actor) (Outcome, error) {
			return g.OpenCheckout(ctx, a, []byte(`{"cartId":"c-1","shipToAddressId":"a-1"}`))
		}, func(s composition.State) string { return s.CheckoutID }},
		{"RegisterShopper", "shopperId", func(g *Gateway, a Actor) (Outcome, error) { return g.RegisterShopper(ctx, a, []byte(`{}`)) }, func(s composition.State) string { return s.ShopperID }},
		{"Login", "shopperId", func(g *Gateway, a Actor) (Outcome, error) { return g.Login(ctx, a, []byte(`{"email":"a@b.c"}`)) }, func(s composition.State) string { return s.ShopperID }},
	}
	rapid.Check(t, func(t *rapid.T) {
		route := rapid.SampledFrom(routes).Draw(t, "route")
		a := pbtActor(t)
		id := rapid.OneOf(pbtID(), rapid.String(), rapid.SampledFrom([]string{"", "../x", "a/b", "ok id"})).Draw(t, "id")
		status := rapid.SampledFrom([]int{200, 201, 202, 204, 400, 404, 409, 500}).Draw(t, "status")
		body := rapid.SampledFrom([]string{"object", "otherField", "garbage", "null", "array"}).Draw(t, "shape")
		raw := map[string]string{
			"object": string(pbtJSON(t, map[string]any{route.field: id})), "otherField": `{"x":"y"}`,
			"garbage": `<not json`, "null": `null`, "array": `[]`,
		}[body]
		g, _ := pbtGateway(pbtFixed(pbtJSONReply(status, raw)))
		out, err := route.run(g, a)
		if err != nil || out.Reply.Status != status || string(out.Reply.Body) != raw {
			t.Fatalf("%s: answer changed or failed: %+v %v", route.name, out.Reply, err)
		}
		want := status >= 200 && status < 300 && body == "object" && composition.ValidID(id)
		if out.SetState != want {
			t.Fatalf("%s: SetState = %v for status %d body %s", route.name, out.SetState, status, raw)
		}
		if !want {
			return
		}
		if route.get(out.State) != id {
			t.Fatalf("%s: adopted %q, want %q", route.name, route.get(out.State), id)
		}
		before, after := a.State, out.State
		// every other field is kept
		switch route.field {
		case "cartId":
			after.CartID = before.CartID
		case "sessionId":
			after.CheckoutID = before.CheckoutID
		default:
			after.ShopperID = before.ShopperID
		}
		if after != before {
			t.Fatalf("%s: other state fields changed: %+v -> %+v", route.name, before, out.State)
		}
	})
}

// pbtRandomObject draws a JSON object with a few keys and scalar or nested values.
func pbtRandomObject(t *rapid.T, label string) map[string]any {
	val := rapid.OneOf(
		rapid.Map(rapid.Int64Range(-1<<62, 1<<62), func(i int64) any { return i }),
		rapid.Map(rapid.String(), func(s string) any { return s }),
		rapid.Map(rapid.Bool(), func(b bool) any { return b }),
		rapid.Just[any](nil),
		rapid.Map(rapid.SliceOfN(rapid.IntRange(0, 9), 0, 3), func(s []int) any { return s }),
	)
	return rapid.MapOfN(rapid.StringMatching(`[a-zA-Z]{1,6}`), val, 0, 5).Draw(t, label)
}

func pbtTrackingReply(kind string) (composition.Reply, error) {
	switch kind {
	case "ok":
		return pbtJSONReply(200, `{"legs":[{"n":1}],"big":12345678901234567890}`), nil
	case "okArray":
		return pbtJSONReply(200, `[1,2]`), nil
	case "badJSON":
		return pbtJSONReply(200, `{"legs":`), nil
	case "fail":
		return pbtJSONReply(404, `{}`), nil
	}
	return composition.Reply{}, errors.New("down")
}

// pbtCheckoutReply is the checkout session of order o-1 in the given condition.
func pbtCheckoutReply(kind, groups string, total int64) (composition.Reply, error) {
	doc := `{"sessionId":"co-1","orderId":"o-1","currency":"EUR","totalMinor":` + fmt.Sprint(total)
	if groups != "" {
		doc += `,"groups":` + groups
	}
	doc += `}`
	switch kind {
	case "match":
		return pbtJSONReply(200, doc), nil
	case "otherOrder":
		return pbtJSONReply(200, strings.Replace(doc, `"o-1"`, `"o-2"`, 1)), nil
	case "fail":
		return pbtJSONReply(500, doc), nil
	case "badJSON":
		return pbtJSONReply(200, `{"orderId":`), nil
	}
	return composition.Reply{}, errors.New("down")
}

// TestGetOrderJoinsTrackingAndTotalsProp: the order document keeps every field the upstream sent and gains
// "tracking" exactly when the tracking answer is a success holding JSON, and "totals" exactly when the cookie's
// checkout session answered with success for this very order; a missing tracking or totals never fails the order.
func TestGetOrderJoinsTrackingAndTotalsProp(t *testing.T) {
	rapid.Check(t, checkGetOrderJoinsTrackingAndTotalsProp)
}

func checkGetOrderJoinsTrackingAndTotalsProp(t *rapid.T) {
	a := Actor{State: composition.State{ShopperID: "sh-1"}}
	if rapid.Bool().Draw(t, "hasCheckout") {
		a.State.CheckoutID = "co-1"
	}
	order := pbtRandomObject(t, "order")
	tracking := rapid.SampledFrom([]string{"ok", "okArray", "badJSON", "fail", "transport"}).Draw(t, "tracking")
	checkout := rapid.SampledFrom([]string{"match", "otherOrder", "fail", "badJSON", "transport"}).Draw(t, "checkout")
	groups := rapid.SampledFrom([]string{"", "[]", `[{"a":1},{"b":"x"}]`, "null"}).Draw(t, "groups")
	total := rapid.Int64Range(-1<<62, 1<<62).Draw(t, "total")

	g, _ := pbtGateway(func(c composition.Call) (composition.Reply, error) {
		switch c.Path {
		case "/orders/o-1":
			return pbtJSONReply(200, string(pbtJSON(t, order))), nil
		case "/orders/o-1/tracking":
			return pbtTrackingReply(tracking)
		}
		return pbtCheckoutReply(checkout, groups, total)
	})
	out, err := g.GetOrder(context.Background(), a, "o-1")
	if err != nil || out.Reply.Status != 200 {
		t.Fatalf("order not served: %v %+v", err, out.Reply)
	}

	want := map[string]any{}
	for k, v := range order {
		want[k] = v
	}
	switch tracking {
	case "ok":
		want["tracking"] = json.RawMessage(`{"legs":[{"n":1}],"big":12345678901234567890}`)
	case "okArray":
		want["tracking"] = json.RawMessage(`[1,2]`)
	}
	if a.State.CheckoutID != "" && checkout == "match" {
		grp := json.RawMessage(groups)
		if groups == "" || groups == "null" {
			grp = json.RawMessage(`[]`)
		}
		want["totals"] = map[string]any{"checkoutId": "co-1", "currency": "EUR", "totalMinor": total, "groups": grp}
	}
	pbtSameJSON(t, out.Reply.Body, pbtJSON(t, want))
}

func pbtScheduleReply(t *rapid.T, kind string, tiers []map[string]any) (composition.Reply, error) {
	switch kind {
	case "ok":
		return pbtJSONReply(200, string(pbtJSON(t, map[string]any{"tiers": tiers}))), nil
	case "fail":
		return pbtJSONReply(503, `{}`), nil
	case "badJSON":
		return pbtJSONReply(200, `{"tiers":[`), nil
	}
	return composition.Reply{}, errors.New("down")
}

// TestBulkQuoteComposesTheBasketProp: the quote page answer carries the postal prefix, the number of lines, the
// total units of the basket, the provider's estimate untouched, and one charge per tier of the schedule ordered by
// tier name (the last entry of a repeated tier wins); an unreadable schedule leaves "charges" an empty list, never null.
func TestBulkQuoteComposesTheBasketProp(t *testing.T) {
	rapid.Check(t, checkBulkQuoteComposesTheBasketProp)
}

func checkBulkQuoteComposesTheBasketProp(t *rapid.T) {
	items := pbtValidItems(t, maxEstimateQuantity)
	tiers := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) map[string]any {
		return map[string]any{"tier": rapid.SampledFrom([]string{"STANDARD", "NEXT_DAY", "SAME_DAY", "A", ""}).Draw(t, "tier"), "charge": map[string]any{"amountMinor": rapid.IntRange(0, 999).Draw(t, "amount")}}
	}), 0, 6).Draw(t, "tiers")
	schedule := rapid.SampledFrom([]string{"ok", "fail", "badJSON", "transport"}).Draw(t, "schedule")
	estimate := `{"estimates":[{"x":1}],"n":98765432109876543210}`

	g, _ := pbtGateway(func(c composition.Call) (composition.Reply, error) {
		if c.Service == composition.DeliveryPromise {
			return pbtJSONReply(200, estimate), nil
		}
		return pbtScheduleReply(t, schedule, tiers)
	})
	postal := "SW1"
	out, err := g.BulkQuote(context.Background(), pbtJSON(t, map[string]any{"postalPrefix": postal, "items": items}))
	if err != nil || out.Reply.Status != 200 {
		t.Fatalf("quote failed: %v %+v", err, out.Reply)
	}
	var ans struct {
		PostalPrefix string
		Lines, Units int
		Delivery     json.RawMessage
		Charges      []struct{ Tier string }
	}
	if json.Unmarshal(out.Reply.Body, &ans) != nil || ans.Charges == nil {
		t.Fatalf("answer %s", out.Reply.Body)
	}
	units := 0
	for _, it := range items {
		units += it.Quantity
	}
	pbtCheckBasketTotals(t, ans.PostalPrefix, ans.Lines, ans.Units, postal, len(items), units)
	pbtSameJSON(t, ans.Delivery, []byte(estimate))

	var wantTiers []string
	if schedule == "ok" {
		for _, tr := range tiers {
			wantTiers = append(wantTiers, tr["tier"].(string))
		}
		sort.Strings(wantTiers)
		wantTiers = slices.Compact(wantTiers)
	}
	got := make([]string, 0, len(ans.Charges))
	for _, c := range ans.Charges {
		got = append(got, c.Tier)
	}
	if len(got) != len(wantTiers) || (len(got) > 0 && !slices.Equal(got, wantTiers)) {
		t.Fatalf("charges for tiers %v, want %v", got, wantTiers)
	}
}

// TestConfirmCheckoutNeverForwardsCardDataProp: a confirmation reaches the payment saga only when it is exactly the
// PSP token (1..256 characters, not a card number) and no card-shaped field in any letter case; then the caller's
// bytes are forwarded unchanged. Anything else is an ErrInvalid before any upstream call.
func TestConfirmCheckoutNeverForwardsCardDataProp(t *testing.T) {
	cardKeys := []string{"pan", "cardNumber", "CVV", "Cvc", "expiry", "cardholder", "security_code", "ExpiryYear"}
	rapid.Check(t, func(t *rapid.T) {
		token := rapid.OneOf(
			rapid.StringMatching(`[a-z_0-9]{1,40}`),
			rapid.SampledFrom([]string{"", "4111111111111111", "4111 1111 1111 1111", "4111-1111-1111-1111", "4111111111111112", strings.Repeat("t", 256), strings.Repeat("t", 257)}),
		).Draw(t, "token")
		doc := map[string]any{"paymentMethodToken": token}
		extra := rapid.SampledFrom([]string{"", "", "", "card", "unknown"}).Draw(t, "extra")
		switch extra {
		case "card":
			doc[rapid.SampledFrom(cardKeys).Draw(t, "cardKey")] = "x"
		case "unknown":
			doc["note"] = "x"
		}
		raw := pbtJSON(t, doc)
		g, up := pbtGateway(pbtFixed(pbtJSONReply(200, `{}`)))
		_, err := g.ConfirmCheckout(context.Background(), Actor{IdempotencyKey: "k"}, "co-1", raw)

		valid := extra == "" && token != "" && len(token) <= maxTokenLen && !composition.LooksLikeCardNumber(token)
		if !valid {
			if !errors.Is(err, composition.ErrInvalid) || len(up.calls) != 0 {
				t.Fatalf("body %s: err = %v, %d upstream calls", raw, err, len(up.calls))
			}
			return
		}
		if err != nil || len(up.calls) != 1 || !bytes.Equal(up.calls[0].Body, raw) {
			t.Fatalf("body %s: err = %v, calls %+v", raw, err, up.calls)
		}
	})
}

// TestBodyLimitsOfCancelAndLoginProp: a cancellation needs a reason of 1..200 bytes and a login an e-mail of
// 1..254 bytes; nothing else in the body; refusals are ErrInvalid with no upstream call.
func TestBodyLimitsOfCancelAndLoginProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 260).Draw(t, "len")
		text := strings.Repeat("a", n)
		extra := rapid.Bool().Draw(t, "extra")
		doc := map[string]any{"reason": text}
		login := rapid.Bool().Draw(t, "login")
		limit := maxReasonLen
		if login {
			doc, limit = map[string]any{"email": text}, maxEmailLen
		}
		if extra {
			doc["more"] = 1
		}
		raw := pbtJSON(t, doc)
		g, up := pbtGateway(pbtFixed(pbtJSONReply(200, `{}`)))
		var err error
		if login {
			_, err = g.Login(context.Background(), Actor{}, raw)
		} else {
			_, err = g.CancelOrder(context.Background(), Actor{IdempotencyKey: "k"}, "o-1", raw)
		}
		valid := !extra && n >= 1 && n <= limit
		if valid != (err == nil) || (!valid && (!errors.Is(err, composition.ErrInvalid) || len(up.calls) != 0)) {
			t.Fatalf("login=%v len=%d extra=%v: err = %v, %d calls", login, n, extra, err, len(up.calls))
		}
	})
}

// TestDecodeStrictRefusesWhatFollowsTheDocumentProp: a document followed by anything but white space, or holding an
// unknown field, is refused; the document alone decodes to what was encoded.
func TestDecodeStrictRefusesWhatFollowsTheDocumentProp(t *testing.T) {
	type doc struct {
		A string `json:"a"`
		B int    `json:"b"`
	}
	rapid.Check(t, func(t *rapid.T) {
		d := doc{A: rapid.String().Draw(t, "a"), B: rapid.Int().Draw(t, "b")}
		raw := pbtJSON(t, d)
		var got doc
		if err := decodeStrict(append(slices.Clone(raw), []byte(rapid.SampledFrom([]string{"", " ", "\n\t "}).Draw(t, "ws"))...), &got); err != nil || got != d {
			t.Fatalf("decodeStrict(%s) = %+v, %v", raw, got, err)
		}
		tail := rapid.SampledFrom([]string{"}", "]", "{}", "x", "0", "null", `"s"`, ",", "\x00"}).Draw(t, "tail")
		if err := decodeStrict(append(slices.Clone(raw), tail...), &got); err == nil {
			t.Fatalf("decodeStrict accepted %s followed by %q", raw, tail)
		}
		unknown := bytes.TrimSuffix(raw, []byte("}"))
		unknown = append(unknown, []byte(`,"zz":1}`)...)
		if err := decodeStrict(unknown, &got); err == nil {
			t.Fatalf("decodeStrict accepted the unknown field in %s", unknown)
		}
	})
}

func pbtCheckBasketTotals(t *rapid.T, gotPostal string, gotLines, gotUnits int, postal string, lines, units int) {
	if gotPostal != postal || gotLines != lines || gotUnits != units {
		t.Fatalf("totals postal %q lines %d units %d, want %q %d %d", gotPostal, gotLines, gotUnits, postal, lines, units)
	}
}
