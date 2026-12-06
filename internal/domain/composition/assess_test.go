package composition

import (
	"reflect"
	"testing"
)

func readyFacts() CartFacts {
	return CartFacts{Open: true, Lines: 1, DestinationSet: true, QuoteIssued: true, AllGroupsSelected: true, NoOfferExpired: true, Ready: true}
}

func codes(a Assessment) []string {
	out := []string{}
	for _, m := range a.Messages {
		out = append(out, m.Code)
	}
	return out
}

func TestAssessCheckout(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*CartFacts)
		status string
		codes  []string
	}{
		{"ready", func(*CartFacts) {}, StatusRequiresEscalation, []string{"shopper-confirms-on-web"}},
		{"not open", func(f *CartFacts) { f.Open = false }, StatusNotOpen, []string{"cart-not-open"}},
		{"not open wins over everything else", func(f *CartFacts) { *f = CartFacts{} }, StatusNotOpen, []string{"cart-not-open"}},
		{"empty cart", func(f *CartFacts) { f.Lines = 0 }, StatusIncomplete, []string{"cart-empty"}},
		{"no destination", func(f *CartFacts) { f.DestinationSet = false }, StatusIncomplete, []string{"destination-required"}},
		{"no quote", func(f *CartFacts) { f.QuoteIssued = false }, StatusIncomplete, []string{"delivery-quote-required"}},
		{"no quote and nothing selected needs only the quote", func(f *CartFacts) { f.QuoteIssued, f.AllGroupsSelected = false, false }, StatusIncomplete, []string{"delivery-quote-required"}},
		{"no selection", func(f *CartFacts) { f.AllGroupsSelected = false }, StatusIncomplete, []string{"delivery-selection-required"}},
		{"expired offer", func(f *CartFacts) { f.NoOfferExpired = false }, StatusIncomplete, []string{"delivery-offer-expired"}},
		{"empty and no destination", func(f *CartFacts) { f.Lines, f.DestinationSet, f.QuoteIssued = 0, false, false }, StatusIncomplete, []string{"cart-empty", "destination-required"}},
		{"empty cart with a destination is not asked for a quote", func(f *CartFacts) { f.Lines, f.QuoteIssued = 0, false }, StatusIncomplete, []string{"cart-empty"}},
		{"unselected and expired", func(f *CartFacts) { f.AllGroupsSelected, f.NoOfferExpired = false, false }, StatusIncomplete, []string{"delivery-selection-required", "delivery-offer-expired"}},
		{"upstream says not ready with no other reason", func(f *CartFacts) { f.Ready = false }, StatusIncomplete, []string{"checkout-not-ready"}},
		{"upstream not ready is not added to a known reason", func(f *CartFacts) { f.Ready, f.Lines = false, 0 }, StatusIncomplete, []string{"cart-empty"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := readyFacts()
			c.mutate(&f)
			got := AssessCheckout(f)
			if got.Status != c.status || !reflect.DeepEqual(codes(got), c.codes) {
				t.Fatalf("status %q codes %v, want %q %v", got.Status, codes(got), c.status, c.codes)
			}
		})
	}
}

func TestAssessCheckoutMessageTypesAndText(t *testing.T) {
	ready := AssessCheckout(readyFacts())
	if len(ready.Messages) != 1 || ready.Messages[0].Type != MessageInfo || ready.Messages[0].Text == "" {
		t.Fatalf("ready messages = %+v", ready.Messages)
	}
	f := readyFacts()
	f.Lines = 0
	f.DestinationSet = false
	f.AllGroupsSelected = false
	f.NoOfferExpired = false
	all := AssessCheckout(f)
	for _, m := range all.Messages {
		if m.Type != MessageError || m.Text == "" || m.Code == "" {
			t.Fatalf("message = %+v", m)
		}
	}
	if m := AssessCheckout(CartFacts{}).Messages[0]; m.Type != MessageError || m.Text == "" {
		t.Fatalf("not-open message = %+v", m)
	}
	f = readyFacts()
	f.Ready = false
	if m := AssessCheckout(f).Messages[0]; m.Type != MessageError || m.Text == "" {
		t.Fatalf("not-ready message = %+v", m)
	}
}
