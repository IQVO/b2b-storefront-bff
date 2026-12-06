package composition

import (
	"reflect"
	"testing"
)

func ids(r []RankedOffer) []string {
	out := make([]string, len(r))
	for i, o := range r {
		out[i] = o.OfferID
	}
	return out
}

func offer(id, tier, earliest, latest string, charge int64, known bool) OfferCandidate {
	return OfferCandidate{OfferID: id, GroupNo: 1, Tier: tier, EarliestDay: earliest, LatestDay: latest, ChargeMinor: charge, ChargeKnown: known}
}

func TestRankOffersOrdering(t *testing.T) {
	cases := []struct {
		name string
		in   []OfferCandidate
		want []string
	}{
		{"earliest day wins over a cheaper later offer",
			[]OfferCandidate{offer("std", "STANDARD", "2026-11-21", "2026-11-23", 0, true), offer("nd", "NEXT_DAY", "2026-11-19", "2026-11-20", 599, true)},
			[]string{"nd", "std"}},
		{"same day: lower charge wins",
			[]OfferCandidate{offer("b", "NEXT_DAY", "2026-11-19", "2026-11-20", 599, true), offer("a", "TWO_DAY", "2026-11-19", "2026-11-21", 299, true)},
			[]string{"a", "b"}},
		{"same day: a known charge beats an unknown one",
			[]OfferCandidate{offer("u", "NEXT_DAY", "2026-11-19", "2026-11-20", 0, false), offer("k", "TWO_DAY", "2026-11-19", "2026-11-21", 900, true)},
			[]string{"k", "u"}},
		{"same day and charge: earlier latest day wins",
			[]OfferCandidate{offer("late", "TWO_DAY", "2026-11-19", "2026-11-22", 100, true), offer("soon", "STANDARD", "2026-11-19", "2026-11-20", 100, true)},
			[]string{"soon", "late"}},
		{"same days and charge: the faster tier wins",
			[]OfferCandidate{offer("std", "STANDARD", "2026-11-19", "2026-11-20", 100, true), offer("nd", "NEXT_DAY", "2026-11-19", "2026-11-20", 100, true)},
			[]string{"nd", "std"}},
		{"an unknown tier ranks after a known one",
			[]OfferCandidate{offer("x", "WARP", "2026-11-19", "2026-11-20", 100, true), offer("c", "CONSOLIDATED", "2026-11-19", "2026-11-20", 100, true)},
			[]string{"c", "x"}},
		{"everything equal: offer id breaks the tie",
			[]OfferCandidate{offer("b", "STANDARD", "2026-11-19", "2026-11-20", 100, true), offer("a", "STANDARD", "2026-11-19", "2026-11-20", 100, true)},
			[]string{"a", "b"}},
		{"unknown charges compare equal and fall through to the next key",
			[]OfferCandidate{offer("b", "STANDARD", "2026-11-19", "2026-11-20", 5, false), offer("a", "STANDARD", "2026-11-19", "2026-11-20", 9, false)},
			[]string{"a", "b"}},
		{"an unreadable day sorts last",
			[]OfferCandidate{offer("bad", "SAME_DAY", "soon", "2026-11-19", 0, true), offer("ok", "STANDARD", "2026-12-30", "2026-12-31", 0, true)},
			[]string{"ok", "bad"}},
		{"an unreadable day sorts last whichever side it is on",
			[]OfferCandidate{offer("ok", "STANDARD", "2026-12-30", "2026-12-31", 0, true), offer("bad", "SAME_DAY", "soon", "2026-11-19", 0, true)},
			[]string{"ok", "bad"}},
		{"two unreadable days fall through to the charge",
			[]OfferCandidate{offer("dear", "STANDARD", "x", "y", 9, true), offer("cheap", "STANDARD", "z", "y", 1, true)},
			[]string{"cheap", "dear"}},
		{"a free offer ranks before a charged one on the same day",
			[]OfferCandidate{offer("paid", "NEXT_DAY", "2026-11-19", "2026-11-20", 1, true), offer("free", "NEXT_DAY", "2026-11-19", "2026-11-20", 0, true)},
			[]string{"free", "paid"}},
		{"empty", nil, []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ids(RankOffers(c.in))
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("order = %v, want %v", got, c.want)
			}
		})
	}
}

func TestRankOffersNumbersFromOneAndKeepsTheInput(t *testing.T) {
	in := []OfferCandidate{offer("b", "STANDARD", "2026-11-21", "2026-11-22", 0, true), offer("a", "NEXT_DAY", "2026-11-19", "2026-11-20", 599, true)}
	got := RankOffers(in)
	if got[0].Rank != 1 || got[1].Rank != 2 || got[0].OfferID != "a" || got[0].ChargeMinor != 599 || got[0].Tier != "NEXT_DAY" {
		t.Fatalf("ranked = %+v", got)
	}
	if in[0].OfferID != "b" {
		t.Fatalf("the input slice was reordered: %+v", in)
	}
}

func TestRankOffersIsDeterministicUnderPermutation(t *testing.T) {
	base := []OfferCandidate{
		offer("a", "NEXT_DAY", "2026-11-19", "2026-11-20", 599, true),
		offer("b", "STANDARD", "2026-11-21", "2026-11-23", 0, true),
		offer("c", "TWO_DAY", "2026-11-19", "2026-11-21", 299, true),
		offer("d", "SAME_DAY", "2026-11-18", "2026-11-18", 999, false),
	}
	want := ids(RankOffers(base))
	perms := [][]int{{3, 2, 1, 0}, {1, 0, 3, 2}, {2, 3, 0, 1}}
	for _, p := range perms {
		in := make([]OfferCandidate, len(base))
		for i, j := range p {
			in[i] = base[j]
		}
		if got := ids(RankOffers(in)); !reflect.DeepEqual(got, want) {
			t.Fatalf("permutation %v ranked %v, want %v", p, got, want)
		}
	}
}
