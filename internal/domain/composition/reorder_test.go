package composition

import (
	"reflect"
	"testing"
)

func TestReorderLinesMergesCapsAndKeepsFirstSeenOrder(t *testing.T) {
	in := []Line{{"b", 2}, {"a", 1}, {"b", 3}, {"c", 60}, {"c", 50}}
	got := ReorderLines(in)
	want := ReorderPlan{
		Lines:  []Line{{"b", 5}, {"a", 1}, {"c", MaxLineQuantity}},
		Capped: []string{"c"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plan = %+v, want %+v", got, want)
	}
	if in[0].Quantity != 2 {
		t.Fatalf("the input was modified: %+v", in)
	}
}

func TestReorderLinesQuantityBoundary(t *testing.T) {
	// 99 is allowed as is; 100 is capped.
	if got := ReorderLines([]Line{{"a", MaxLineQuantity}}); len(got.Capped) != 0 || got.Lines[0].Quantity != MaxLineQuantity {
		t.Fatalf("99 plan = %+v", got)
	}
	if got := ReorderLines([]Line{{"a", MaxLineQuantity + 1}}); !reflect.DeepEqual(got.Capped, []string{"a"}) || got.Lines[0].Quantity != MaxLineQuantity {
		t.Fatalf("100 plan = %+v", got)
	}
	// A sum that crosses the cap reports the item once.
	if got := ReorderLines([]Line{{"a", 60}, {"a", 60}, {"a", 1}}); !reflect.DeepEqual(got.Capped, []string{"a"}) || got.Lines[0].Quantity != MaxLineQuantity {
		t.Fatalf("sum plan = %+v", got)
	}
}

func TestReorderLinesDropsLinesWithoutQuantity(t *testing.T) {
	got := ReorderLines([]Line{{"a", 0}, {"b", -2}, {"c", 1}})
	if !reflect.DeepEqual(got.Lines, []Line{{"c", 1}}) {
		t.Fatalf("lines = %+v", got.Lines)
	}
}

func TestReorderLinesTruncatesAtTheCartLimit(t *testing.T) {
	in := make([]Line, 0, MaxCartLines+3)
	for i := range MaxCartLines + 3 {
		in = append(in, Line{CatalogItemID: "p" + string(rune('A'+i/26)) + string(rune('a'+i%26)), Quantity: 1})
	}
	got := ReorderLines(in)
	if len(got.Lines) != MaxCartLines || got.Dropped != 3 {
		t.Fatalf("lines %d dropped %d, want %d and 3", len(got.Lines), got.Dropped, MaxCartLines)
	}
	if got.Lines[0] != in[0] || got.Lines[MaxCartLines-1] != in[MaxCartLines-1] {
		t.Fatal("truncation must keep the first lines in order")
	}
	exact := ReorderLines(in[:MaxCartLines])
	if len(exact.Lines) != MaxCartLines || exact.Dropped != 0 {
		t.Fatalf("exactly the limit: lines %d dropped %d", len(exact.Lines), exact.Dropped)
	}
}

func TestReorderLinesOfNothing(t *testing.T) {
	got := ReorderLines(nil)
	if got.Lines == nil || len(got.Lines) != 0 || got.Capped != nil || got.Dropped != 0 {
		t.Fatalf("plan = %+v", got)
	}
}

func TestReorderAvailability(t *testing.T) {
	cases := []struct {
		name                        string
		found, inStock, purchasable bool
		wantAvailable               bool
		wantReason                  string
	}{
		{"available", true, true, true, true, ""},
		{"out of stock", true, false, true, false, ReasonOutOfStock},
		{"not purchasable", true, true, false, false, ReasonNotPurchasable},
		{"neither: not purchasable wins", true, false, false, false, ReasonNotPurchasable},
		{"not found", false, true, true, false, ReasonProductNotFound},
	}
	for _, c := range cases {
		reason := UnavailableReason(c.found, c.inStock, c.purchasable)
		if reason != c.wantReason || (reason == "") != c.wantAvailable {
			t.Errorf("%s: reason %q, want %q", c.name, reason, c.wantReason)
		}
	}
}

func TestPriceAdjusted(t *testing.T) {
	usd := func(n int64) *Price { return &Price{AmountMinor: n, Currency: "USD"} }
	cases := []struct {
		name            string
		effective, list *Price
		want            bool
	}{
		{"same", usd(100), usd(100), false},
		{"discounted", usd(90), usd(100), true},
		{"raised", usd(110), usd(100), true},
		{"other currency", &Price{AmountMinor: 100, Currency: "EUR"}, usd(100), true},
		{"no list price", usd(100), nil, false},
		{"no effective price", nil, usd(100), false},
		{"neither", nil, nil, false},
	}
	for _, c := range cases {
		if got := PriceAdjusted(c.effective, c.list); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
