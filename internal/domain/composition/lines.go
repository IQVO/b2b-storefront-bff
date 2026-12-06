package composition

import (
	"cmp"
	"fmt"
	"slices"
)

// Cart line limits of the shopping-cart contract (LineInput) plus a cap on the
// distinct lines of one replacement.
const (
	MaxLineQuantity = 99
	MaxCartLines    = 50
)

// Line is one cart line: a catalog item and how many of it.
type Line struct {
	CatalogItemID string
	Quantity      int
}

// LineOps is what turns the current lines of a cart into the desired ones.
// Each list is ordered by catalog item id, so applying it is deterministic.
type LineOps struct {
	Remove []string
	Set    []Line
	Add    []Line
}

// Empty reports whether no operation is needed.
func (o LineOps) Empty() bool { return len(o.Remove) == 0 && len(o.Set) == 0 && len(o.Add) == 0 }

// ValidateLines checks the desired lines of a replace-all update: at most
// MaxCartLines, each id a valid resource id that appears once, each quantity
// between 1 and MaxLineQuantity. An empty list is valid and empties the cart.
func ValidateLines(lines []Line) error {
	if len(lines) > MaxCartLines {
		return Invalid(fmt.Sprintf("a cart holds at most %d distinct lines", MaxCartLines))
	}
	seen := make(map[string]struct{}, len(lines))
	for _, l := range lines {
		if !ValidID(l.CatalogItemID) || len(l.CatalogItemID) > 64 {
			return Invalid("every line needs a valid catalogItemId")
		}
		if l.Quantity < 1 || l.Quantity > MaxLineQuantity {
			return Invalid(fmt.Sprintf("every line quantity must be between 1 and %d", MaxLineQuantity))
		}
		if _, dup := seen[l.CatalogItemID]; dup {
			return Invalid("each catalogItemId may appear once")
		}
		seen[l.CatalogItemID] = struct{}{}
	}
	return nil
}

// DiffLines computes the replace-all operations: lines missing from desired
// are removed, lines with another quantity are set, new lines are added, and a
// line already as desired is left alone.
func DiffLines(current, desired []Line) LineOps {
	have := make(map[string]int, len(current))
	for _, l := range current {
		have[l.CatalogItemID] = l.Quantity
	}
	want := make(map[string]struct{}, len(desired))
	var ops LineOps
	for _, l := range desired {
		want[l.CatalogItemID] = struct{}{}
		qty, exists := have[l.CatalogItemID]
		if !exists {
			ops.Add = append(ops.Add, l)
		} else if qty != l.Quantity {
			ops.Set = append(ops.Set, l)
		}
	}
	for _, l := range current {
		if _, keep := want[l.CatalogItemID]; !keep {
			ops.Remove = append(ops.Remove, l.CatalogItemID)
		}
	}
	byItem := func(a, b Line) int { return cmp.Compare(a.CatalogItemID, b.CatalogItemID) }
	slices.Sort(ops.Remove)
	slices.SortFunc(ops.Set, byItem)
	slices.SortFunc(ops.Add, byItem)
	return ops
}
