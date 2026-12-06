package composition

// The pure rules of the reorder suggestion (suggest_reorder, docs/adr/0009):
// what a past order's lines become as suggested cart lines, whether the
// product behind a line can be bought today, and whether its price today is
// not the list price. No clock, no I/O, no model: the same order and the same
// catalog always give the same answer.

// Why a suggested line is not available. Stable codes, never prose.
const (
	ReasonProductNotFound = "product-not-found"
	ReasonNotPurchasable  = "not-purchasable"
	ReasonOutOfStock      = "out-of-stock"
)

// ReorderPlan is the lines of an order as the lines of a suggested cart: every
// item once, in the order it first appeared, within the cart limits.
type ReorderPlan struct {
	// Lines are at most MaxCartLines, each quantity within 1..MaxLineQuantity.
	Lines []Line
	// Capped lists the items whose summed quantity was cut to MaxLineQuantity.
	Capped []string
	// Dropped counts the distinct items left out past MaxCartLines.
	Dropped int
}

// ReorderLines merges the lines of an order into the lines of a suggested
// cart. An item that appears on several order lines becomes one line with the
// summed quantity, cut to MaxLineQuantity (the item is then reported in
// Capped); a line with no positive quantity is ignored; items past
// MaxCartLines are counted in Dropped. The input is never modified.
func ReorderLines(in []Line) ReorderPlan {
	plan := ReorderPlan{Lines: []Line{}}
	at := make(map[string]int, len(in))
	for _, l := range in {
		if l.Quantity < 1 {
			continue
		}
		if i, seen := at[l.CatalogItemID]; seen {
			plan.Lines[i].Quantity += l.Quantity
			continue
		}
		at[l.CatalogItemID] = len(plan.Lines)
		plan.Lines = append(plan.Lines, l)
	}
	plan.Dropped = max(0, len(plan.Lines)-MaxCartLines)
	plan.Lines = plan.Lines[:min(len(plan.Lines), MaxCartLines)]
	for i := range plan.Lines {
		if plan.Lines[i].Quantity > MaxLineQuantity {
			plan.Lines[i].Quantity = MaxLineQuantity
			plan.Capped = append(plan.Capped, plan.Lines[i].CatalogItemID)
		}
	}
	return plan
}

// UnavailableReason says why a product cannot be put in a cart today, or ""
// when it can. found is false when the catalog does not know the product any
// more; a product that cannot be purchased is reported as such even when it is
// also out of stock.
func UnavailableReason(found, inStock, purchasable bool) string {
	if !found {
		return ReasonProductNotFound
	}
	if !purchasable {
		return ReasonNotPurchasable
	}
	if !inStock {
		return ReasonOutOfStock
	}
	return ""
}

// Price is an amount in minor units of a currency.
type Price struct {
	AmountMinor int64
	Currency    string
}

// PriceAdjusted reports whether the product's current effective price is not
// its list price (a promotion is in force, or the price moved off the list).
// The order records no unit price, so this is the only price change the
// storefront can state on its own; it is false when either price is unknown.
func PriceAdjusted(effective, list *Price) bool {
	if effective == nil || list == nil {
		return false
	}
	return *effective != *list
}
