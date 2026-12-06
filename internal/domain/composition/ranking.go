package composition

import (
	"cmp"
	"slices"
	"time"
)

// RankingBasis states, once, how delivery offers are ordered. The ranking is
// code: a model only words the result, it never decides it.
const RankingBasis = "earliest delivery day first, then lowest delivery charge, then latest delivery day, then faster tier, then offer id"

// dayLayout is the calendar day a quoted offer window is read in.
const dayLayout = "2006-01-02"

// tierSpeed orders the tiers fastest first; an unknown tier sorts after all.
var tierSpeed = map[string]int{"SAME_DAY": 0, "NEXT_DAY": 1, "TWO_DAY": 2, "STANDARD": 3, "CONSOLIDATED": 4}

// OfferCandidate is one quoted delivery offer to rank. The days are calendar
// days (YYYY-MM-DD) of the destination; ChargeKnown is false when the charge
// schedule could not be read, which ranks after every known charge.
type OfferCandidate struct {
	OfferID     string
	GroupNo     int
	Tier        string
	EarliestDay string
	LatestDay   string
	ChargeMinor int64
	ChargeKnown bool
}

// RankedOffer is an offer with its 1-based position in its group.
type RankedOffer struct {
	OfferCandidate
	Rank int
}

// RankOffers orders the offers of ONE shipment group and numbers them from 1;
// rank 1 is the recommendation. The order is total, so the same input always
// gives the same output: earliest delivery day, then lowest known charge (an
// unknown charge last), then latest delivery day, then faster tier, then
// offer id. An unreadable day sorts after every readable one.
func RankOffers(offers []OfferCandidate) []RankedOffer {
	sorted := slices.Clone(offers)
	slices.SortStableFunc(sorted, compareOffers)
	out := make([]RankedOffer, len(sorted))
	for i, o := range sorted {
		out[i] = RankedOffer{OfferCandidate: o, Rank: i + 1}
	}
	return out
}

// compareOffers is the ranking key, one comparison per criterion in order.
func compareOffers(a, b OfferCandidate) int {
	return cmp.Or(
		compareDays(a.EarliestDay, b.EarliestDay),
		compareCharge(a, b),
		compareDays(a.LatestDay, b.LatestDay),
		cmp.Compare(speedOf(a.Tier), speedOf(b.Tier)),
		cmp.Compare(a.OfferID, b.OfferID),
	)
}

// compareCharge puts a known charge before an unknown one and the lower known
// charge first; two unknown charges are equal.
func compareCharge(a, b OfferCandidate) int {
	if a.ChargeKnown != b.ChargeKnown {
		if a.ChargeKnown {
			return -1
		}
		return 1
	}
	if !a.ChargeKnown {
		return 0
	}
	return cmp.Compare(a.ChargeMinor, b.ChargeMinor)
}

// compareDays is -1, 0 or 1; a day that does not parse is later than any that
// does, and two that do not parse are equal.
func compareDays(a, b string) int {
	ta, errA := time.Parse(dayLayout, a)
	tb, errB := time.Parse(dayLayout, b)
	if errA != nil && errB != nil {
		return 0
	}
	if errA != nil {
		return 1
	}
	if errB != nil {
		return -1
	}
	return ta.Compare(tb)
}

func speedOf(tier string) int {
	if s, ok := tierSpeed[tier]; ok {
		return s
	}
	return len(tierSpeed)
}
