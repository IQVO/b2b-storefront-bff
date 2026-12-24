package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// pbtAnswerByPath answers the upstream calls of a composition from arbitrary bytes keyed by path; a path that is not
// listed answers 200 with an empty object.
func pbtAnswerByPath(by map[string][]byte) func(composition.Call) (composition.Reply, error) {
	return func(c composition.Call) (composition.Reply, error) {
		if b, ok := by[c.Path]; ok {
			return composition.Reply{Status: 200, ContentType: "application/json", Body: b}, nil
		}
		return pbtJSONReply(200, `{}`), nil
	}
}

// pbtUnavailable is the only failure a composition may hand back for an upstream answer it cannot read.
func pbtUnavailable(err error) bool { return errors.Is(err, composition.ErrUpstreamUnavailable) }

// FuzzDeliveryDatesComposition: any quote and any charge schedule bytes from the upstream either compose into an
// answer that is one JSON object (postalPrefix, a tiers array, an unavailable array) or fail as upstream-unavailable;
// never a panic, never invalid JSON, never a null list.
func FuzzDeliveryDatesComposition(f *testing.F) {
	f.Add([]byte(`{"offers":[{"state":"QUOTED","tier":"STANDARD","window":{"earliest":"a","latest":"b"},"expiresAt":"c"}],"unavailable":[{"tier":"SAME_DAY"}]}`), []byte(`{"tiers":[{"tier":"STANDARD","charge":{"amountMinor":5},"freeOver":null}]}`))
	f.Add([]byte(`null`), []byte(`null`))
	f.Add([]byte(`{"offers":null}`), []byte(`{"tiers":[{"tier":1}]}`))
	f.Add([]byte(`{"offers":[null,{"state":"QUOTED","consolidationEligible":true}]}`), []byte(`[]`))
	f.Add([]byte(`{"offers":[{"window":[]}]}`), []byte(`{"tiers":[{"tier":"x","charge":1e999}]}`))
	f.Fuzz(func(t *testing.T, quote, schedule []byte) {
		g, _ := pbtGateway(pbtAnswerByPath(map[string][]byte{"/delivery-quotes": quote, "/delivery-charge-schedules/current": schedule}))
		out, err := g.DeliveryDates(context.Background(), keyed, "p-1", []byte(`{"postalPrefix":"123"}`))
		if err != nil {
			if !pbtUnavailable(err) {
				t.Fatalf("unclassified failure: %v", err)
			}
			return
		}
		var ans struct {
			PostalPrefix string
			Tiers        []json.RawMessage
			Unavailable  []json.RawMessage
		}
		if json.Unmarshal(out.Reply.Body, &ans) != nil || ans.PostalPrefix != "123" || ans.Tiers == nil || ans.Unavailable == nil {
			t.Fatalf("answer %q is not a composed date answer", out.Reply.Body)
		}
	})
}

// FuzzBulkQuoteComposition: any estimate and schedule bytes either compose into one JSON object with a
// charges array or fail as upstream-unavailable; the estimate travels under "delivery" as the same JSON value.
func FuzzBulkQuoteComposition(f *testing.F) {
	f.Add([]byte(`{"estimates":[]}`), []byte(`{"tiers":[{"tier":"STANDARD","charge":{"amountMinor":5}}]}`))
	f.Add([]byte(``), []byte(`null`))
	f.Add([]byte(`null`), []byte(`{"tiers":null}`))
	f.Add([]byte(` [1] `), []byte(`{"tiers":[{"tier":"b"},{"tier":"a"},{"tier":"b"}]}`))
	f.Add([]byte("{\"a\":\"\xff\"}"), []byte(`{}`))
	f.Fuzz(func(t *testing.T, estimate, schedule []byte) {
		g, _ := pbtGateway(pbtAnswerByPath(map[string][]byte{"/delivery-estimates": estimate, "/delivery-charge-schedules/current": schedule}))
		out, err := g.BulkQuote(context.Background(), []byte(`{"postalPrefix":"123","items":[{"catalogItemId":"i-1","quantity":3},{"catalogItemId":"i-2","quantity":4}]}`))
		if err != nil {
			if !pbtUnavailable(err) {
				t.Fatalf("unclassified failure: %v", err)
			}
			return
		}
		var ans struct {
			Lines, Units int
			Delivery     json.RawMessage
			Charges      []struct{ Tier string }
		}
		if json.Unmarshal(out.Reply.Body, &ans) != nil || ans.Charges == nil || ans.Lines != 2 || ans.Units != 7 {
			t.Fatalf("answer %q is not a composed quote", out.Reply.Body)
		}
		for i := 1; i < len(ans.Charges); i++ {
			if ans.Charges[i-1].Tier >= ans.Charges[i].Tier {
				t.Fatalf("charges are not strictly ordered by tier: %q", out.Reply.Body)
			}
		}
	})
}

// FuzzGetOrderComposition: any order, tracking and checkout-session bytes either join into one JSON document or
// fail as upstream-unavailable; the answer always parses and, when the order reply was an object, keeps its fields.
func FuzzGetOrderComposition(f *testing.F) {
	f.Add([]byte(`{"orderId":"o-1","status":"PLACED"}`), []byte(`{"legs":[]}`), []byte(`{"sessionId":"co-1","orderId":"o-1","currency":"EUR","totalMinor":100,"groups":[{}]}`), true)
	f.Add([]byte(`null`), []byte(`{"legs":[]}`), []byte(`{}`), false)
	f.Add([]byte(`[]`), []byte(`1`), []byte(`{"orderId":"o-1","totalMinor":1.5}`), true)
	f.Add([]byte(`{"tracking":1}`), []byte(`nope`), []byte(`{"orderId":"o-1","groups":null}`), true)
	f.Fuzz(func(t *testing.T, order, tracking, checkout []byte, withCheckout bool) {
		g, _ := pbtGateway(pbtAnswerByPath(map[string][]byte{
			"/orders/o-1": order, "/orders/o-1/tracking": tracking, "/checkout-sessions/co-1": checkout,
		}))
		a := Actor{State: composition.State{ShopperID: "sh-1"}}
		if withCheckout {
			a.State.CheckoutID = "co-1"
		}
		out, err := g.GetOrder(context.Background(), a, "o-1")
		if err != nil {
			if !pbtUnavailable(err) {
				t.Fatalf("unclassified failure: %v", err)
			}
			return
		}
		if !json.Valid(out.Reply.Body) {
			t.Fatalf("answer %q is not JSON", out.Reply.Body)
		}
		pbtKeepsOrderFields(t, order, out.Reply.Body)
	})
}

// FuzzStateAdoptionFromAnswers: any upstream answer body to the use cases that remember an id: the state they set
// only ever holds valid ids, and the answer they relay is the upstream's own.
func FuzzStateAdoptionFromAnswers(f *testing.F) {
	f.Add([]byte(`{"cartId":"c-1","sessionId":"s-1","shopperId":"sh-1"}`), 201)
	f.Add([]byte(`{"cartId":"../x"}`), 200)
	f.Add([]byte(`null`), 200)
	f.Add([]byte(`{"shopperId":["a"]}`), 200)
	f.Fuzz(func(t *testing.T, body []byte, status int) {
		g, _ := pbtGateway(pbtFixed(composition.Reply{Status: status, Body: body}))
		ctx := context.Background()
		a := Actor{State: composition.State{ShopperID: "sh-0", CartID: "c-0"}, IdempotencyKey: "k"}
		for name, run := range map[string]func() (Outcome, error){
			"CreateCart":      func() (Outcome, error) { return g.CreateCart(ctx, a, []byte(`{}`)) },
			"OpenCheckout":    func() (Outcome, error) { return g.OpenCheckout(ctx, a, []byte(`{"shipToAddressId":"a-1"}`)) },
			"RegisterShopper": func() (Outcome, error) { return g.RegisterShopper(ctx, a, body) },
			"Login":           func() (Outcome, error) { return g.Login(ctx, a, []byte(`{"email":"a@b.c"}`)) },
		} {
			out, err := run()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if out.Reply.Status != status || string(out.Reply.Body) != string(body) {
				t.Fatalf("%s altered the answer", name)
			}
			if !out.SetState {
				continue
			}
			for _, id := range []string{out.State.CartID, out.State.ShopperID, out.State.CheckoutID} {
				if id != "" && !composition.ValidID(id) {
					t.Fatalf("%s stored the invalid id %q", name, id)
				}
			}
		}
	})
}

// FuzzRequestBodies: any request body handed to every use case that reads one: no panic; a refusal is ErrInvalid
// (or the session error) with no upstream call at all; whatever reaches the cart or checkout service is a body the
// edge accepts, and a confirmation never forwards a card number or a card-shaped field.
func FuzzRequestBodies(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `null`, `[]`, `{"postalPrefix":"123","items":[{"catalogItemId":"i-1","quantity":2}]}`,
		`{"lines":[{"catalogItemId":"i-1","quantity":2}]}`, `{"paymentMethodToken":"tok_1"}`,
		`{"paymentMethodToken":"4111111111111111"}`, `{"paymentMethodToken":"t","CVV":"1"}`, `{"paymentMethodToken":"a","paymentMethodToken":"4111111111111111"}`,
		`{"reason":"x"}`, `{"email":"a@b.c"}`, `{"cartId":"c-1","shipToAddressId":"a-1"}`, `{"postalPrefix":"123"}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		ctx := context.Background()
		a := Actor{State: composition.State{ShopperID: "sh-1", CartID: "c-1"}, IdempotencyKey: "k"}
		g, up := pbtGateway(func(c composition.Call) (composition.Reply, error) {
			if c.Method == "POST" && c.Path == "/carts" {
				return pbtJSONReply(201, `{"cartId":"c-9"}`), nil
			}
			return pbtJSONReply(200, `{}`), nil
		})
		for name, run := range map[string]func() error{
			"QuickOrder":        func() error { _, err := g.QuickOrder(ctx, a, body); return err },
			"BulkQuote":         func() error { _, err := g.BulkQuote(ctx, body); return err },
			"DeliveryEstimates": func() error { _, err := g.DeliveryEstimates(ctx, body); return err },
			"DeliveryDates":     func() error { _, err := g.DeliveryDates(ctx, a, "p-1", body); return err },
			"OpenCheckout":      func() error { _, err := g.OpenCheckout(ctx, a, body); return err },
			"ConfirmCheckout":   func() error { _, err := g.ConfirmCheckout(ctx, a, "co-1", body); return err },
			"CancelOrder":       func() error { _, err := g.CancelOrder(ctx, a, "o-1", body); return err },
			"Login":             func() error { _, err := g.Login(ctx, a, body); return err },
		} {
			up.calls = nil
			err := run()
			if errors.Is(err, composition.ErrInvalid) && len(up.calls) != 0 {
				t.Fatalf("%s refused the body but made %d upstream calls", name, len(up.calls))
			}
			if err != nil && !errors.Is(err, composition.ErrInvalid) && !errors.Is(err, composition.ErrNoSession) {
				t.Fatalf("%s: unexpected failure %v", name, err)
			}
			if name == "ConfirmCheckout" {
				pbtNoCardInForwarded(t, up.calls)
			}
		}
	})
}

func pbtNoCardInForwarded(t *testing.T, calls []composition.Call) {
	for _, c := range calls {
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(c.Body, &probe); err != nil {
			t.Fatalf("forwarded a confirmation that is not an object: %q", c.Body)
		}
		for k := range probe {
			if composition.IsCardFieldName(k) {
				t.Fatalf("forwarded the card field %q: %s", k, c.Body)
			}
		}
		var req struct {
			PaymentMethodToken string `json:"paymentMethodToken"`
		}
		if err := json.Unmarshal(c.Body, &req); err != nil || req.PaymentMethodToken == "" || len(req.PaymentMethodToken) > maxTokenLen || composition.LooksLikeCardNumber(req.PaymentMethodToken) {
			t.Fatalf("forwarded a confirmation with the token %q (%v): %s", req.PaymentMethodToken, err, c.Body)
		}
	}
}

// pbtKeepsOrderFields: when the upstream order was a JSON object the composed answer is one too and has every field of it.
func pbtKeepsOrderFields(t *testing.T, order, answer []byte) {
	var kept map[string]json.RawMessage
	if json.Unmarshal(order, &kept) != nil || kept == nil {
		return
	}
	var got map[string]json.RawMessage
	if json.Unmarshal(answer, &got) != nil {
		t.Fatalf("answer %q is not an object although the order was one", answer)
	}
	for k := range kept {
		if _, ok := got[k]; !ok {
			t.Fatalf("answer %q lost the order field %q", answer, k)
		}
	}
}
