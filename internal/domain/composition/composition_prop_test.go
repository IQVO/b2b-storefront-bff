package composition

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

var pbtIDModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func pbtID() *rapid.Generator[string] {
	return rapid.StringMatching(`[A-Za-z0-9][A-Za-z0-9._-]{0,127}`)
}

// pbtMaybeID is an id or nothing (a state field the cookie may not carry).
func pbtMaybeID() *rapid.Generator[string] {
	return rapid.OneOf(rapid.Just(""), pbtID())
}

// TestValidIDMatchesItsDocumentedShapeProp: ValidID accepts exactly 1..128 characters of [A-Za-z0-9._-]
// starting with an alphanumeric, and nothing it accepts can alter an upstream path.
func TestValidIDMatchesItsDocumentedShapeProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(rapid.String(), pbtID(), rapid.StringMatching(`[A-Za-z0-9._ /:%?#-]{0,6}`)).Draw(t, "s")
		got, want := ValidID(s), pbtIDModel.MatchString(s)
		if got != want {
			t.Fatalf("ValidID(%q) = %v, want %v", s, got, want)
		}
		if got && (url.PathEscape(s) != s || strings.ContainsAny(s, "/:?#%\\") || s == "." || s == "..") {
			t.Fatalf("ValidID(%q) accepts an id that can alter a path", s)
		}
	})
}

// TestStateCookieRoundTripProp: a state whose fields are empty or valid ids survives Encode then DecodeState.
func TestStateCookieRoundTripProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := State{CartID: pbtMaybeID().Draw(t, "cart"), ShopperID: pbtMaybeID().Draw(t, "shopper"), CheckoutID: pbtMaybeID().Draw(t, "checkout")}
		if got := DecodeState(s.Encode()); got != s {
			t.Fatalf("DecodeState(Encode(%+v)) = %+v", s, got)
		}
	})
}

// TestDecodeStateNeverCarriesAnInvalidIDProp: whatever the cookie holds, every id of the decoded state is empty or
// valid, and decoding what was decoded changes nothing.
func TestDecodeStateNeverCarriesAnInvalidIDProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		raw := rapid.OneOf(
			rapid.String(),
			rapid.StringMatching(`([cskx]=[A-Za-z0-9._%/ -]{0,8}&?){0,6}`),
		).Draw(t, "cookie")
		st := DecodeState(raw)
		for _, id := range []string{st.CartID, st.ShopperID, st.CheckoutID} {
			if id != "" && !ValidID(id) {
				t.Fatalf("DecodeState(%q) kept the invalid id %q", raw, id)
			}
		}
		if again := DecodeState(st.Encode()); again != st {
			t.Fatalf("decode is not stable: %+v then %+v", st, again)
		}
	})
}

// pbtKeyParts draws a (route, subject, client key) triple from the domains MintKey is called with: a method and an
// allowlisted-looking path, a valid id and a valid page key. None of them can hold a NUL (see PBT.md, O1).
func pbtKeyParts(t *rapid.T) [3]string {
	return [3]string{
		rapid.StringMatching(`(GET|POST|PUT|DELETE) /[a-z0-9/-]{0,20}`).Draw(t, "route"),
		pbtID().Draw(t, "subject"),
		rapid.StringMatching(`[!-~]{1,128}`).Draw(t, "clientKey"),
	}
}

// TestMintKeyProp: the minted key is deterministic, is itself an acceptable client key of fixed shape, and two
// different (route, subject, clientKey) triples never mint the same key (the field separator cannot be forged).
func TestMintKeyProp(t *testing.T) {
	shape := regexp.MustCompile(`^sf-[0-9a-f]{40}$`)
	rapid.Check(t, func(t *rapid.T) {
		a, b := pbtKeyParts(t), pbtKeyParts(t)
		ka, kb := MintKey(a[0], a[1], a[2]), MintKey(b[0], b[1], b[2])
		if !shape.MatchString(ka) || !ValidClientKey(ka) {
			t.Fatalf("MintKey(%q) = %q has the wrong shape", a, ka)
		}
		if ka != MintKey(a[0], a[1], a[2]) {
			t.Fatalf("MintKey is not deterministic for %q", a)
		}
		if a != b && ka == kb {
			t.Fatalf("MintKey collides: %q and %q both give %q", a, b, ka)
		}
		// moving a character across a field boundary must change the key
		if a[1] != "" {
			moved := MintKey(a[0]+a[1][:1], a[1][1:], a[2])
			if moved == ka {
				t.Fatalf("MintKey ignores the field boundary of %q", a)
			}
		}
	})
}

// TestValidClientKeyProp: 1..128 visible ASCII characters, nothing else.
func TestValidClientKeyProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		k := rapid.OneOf(rapid.String(), rapid.StringMatching(`[!-~]{0,130}`), rapid.StringMatching(`[ -~\x7f\t]{0,4}`)).Draw(t, "key")
		want := len(k) >= 1 && len(k) <= 128 && strings.IndexFunc(k, func(r rune) bool { return r < '!' || r > '~' }) < 0
		if got := ValidClientKey(k); got != want {
			t.Fatalf("ValidClientKey(%q) = %v, want %v", k, got, want)
		}
	})
}

func pbtLine() *rapid.Generator[Line] {
	return rapid.Custom(func(t *rapid.T) Line {
		return Line{
			CatalogItemID: rapid.SampledFrom([]string{"a", "b", "c", "d", "e", "f", "g", "h"}).Draw(t, "item"),
			Quantity:      rapid.IntRange(1, MaxLineQuantity).Draw(t, "qty"),
		}
	})
}

func pbtLines() *rapid.Generator[[]Line] {
	return rapid.SliceOfNDistinct(pbtLine(), 0, 8, func(l Line) string { return l.CatalogItemID })
}

func pbtQtys(ls []Line) map[string]int {
	m := make(map[string]int, len(ls))
	for _, l := range ls {
		m[l.CatalogItemID] = l.Quantity
	}
	return m
}

// pbtDifferingLines counts the items that are missing, extra or of another quantity between two carts.
func pbtDifferingLines(cur, want []Line) int {
	differing := 0
	cm, wm := pbtQtys(cur), pbtQtys(want)
	for id, q := range wm {
		if cq, ok := cm[id]; !ok || cq != q {
			differing++
		}
	}
	for id := range cm {
		if _, ok := wm[id]; !ok {
			differing++
		}
	}
	return differing
}

// TestDiffLinesTurnsCurrentIntoDesiredProp: applying the operations to the current lines gives exactly the desired
// lines; the operations are minimal (nothing for a line already as desired), disjoint and sorted; and diffing a cart
// against itself is a no-op.
func TestDiffLinesTurnsCurrentIntoDesiredProp(t *testing.T) {
	rapid.Check(t, checkDiffLinesTurnsCurrentIntoDesiredProp)
}

func checkDiffLinesTurnsCurrentIntoDesiredProp(t *rapid.T) {
	cur, want := pbtLines().Draw(t, "current"), pbtLines().Draw(t, "desired")
	ops := DiffLines(cur, want)

	have := pbtQtys(cur)
	for _, id := range ops.Remove {
		if _, ok := have[id]; !ok {
			t.Fatalf("removes %q which the cart does not hold", id)
		}
		delete(have, id)
	}
	for _, l := range ops.Set {
		if q, ok := have[l.CatalogItemID]; !ok || q == l.Quantity {
			t.Fatalf("set %+v is not a change of an existing line (have %v)", l, have)
		}
		have[l.CatalogItemID] = l.Quantity
	}
	for _, l := range ops.Add {
		if _, ok := have[l.CatalogItemID]; ok {
			t.Fatalf("add %+v of a line the cart already holds", l)
		}
		have[l.CatalogItemID] = l.Quantity
	}
	if w := pbtQtys(want); !mapsEqual(have, w) {
		t.Fatalf("applying %+v to %+v gives %v, want %v", ops, cur, have, w)
	}

	differing := pbtDifferingLines(cur, want)
	if n := len(ops.Remove) + len(ops.Set) + len(ops.Add); n != differing {
		t.Fatalf("%d operations for %d differing lines: %+v", n, differing, ops)
	}
	if ops.Empty() != (differing == 0) {
		t.Fatalf("Empty() = %v with %d differing lines", ops.Empty(), differing)
	}
	if !slices.IsSorted(ops.Remove) || !slices.IsSortedFunc(ops.Set, pbtByItem) || !slices.IsSortedFunc(ops.Add, pbtByItem) {
		t.Fatalf("operations are not ordered by item: %+v", ops)
	}
	if !DiffLines(want, want).Empty() {
		t.Fatalf("diffing %+v against itself is not empty", want)
	}
}

func pbtByItem(a, b Line) int { return strings.Compare(a.CatalogItemID, b.CatalogItemID) }

func mapsEqual(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// TestValidateLinesProp: ValidateLines accepts exactly at most 50 lines, each with a valid id of at most 64
// characters appearing once and a quantity of 1..99; every refusal is an ErrInvalid.
func TestValidateLinesProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		id := rapid.OneOf(
			rapid.SampledFrom([]string{"a", "b", "c", "d", "e", "f", "g", "h"}),
			rapid.SampledFrom([]string{"a", "b", "c", "d", "e", "f", "g", "h"}),
			rapid.SampledFrom([]string{"bad id", "", "x/y"}),
			rapid.StringMatching(`[a-z]{60,70}`),
		)
		lines := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) Line {
			return Line{CatalogItemID: id.Draw(t, "id"), Quantity: rapid.IntRange(-2, MaxLineQuantity+2).Draw(t, "qty")}
		}), 0, 6).Draw(t, "lines")

		want := true
		seen := map[string]bool{}
		for _, l := range lines {
			if !ValidID(l.CatalogItemID) || len(l.CatalogItemID) > 64 || l.Quantity < 1 || l.Quantity > MaxLineQuantity || seen[l.CatalogItemID] {
				want = false
			}
			seen[l.CatalogItemID] = true
		}
		err := ValidateLines(lines)
		if (err == nil) != want {
			t.Fatalf("ValidateLines(%+v) = %v, want valid=%v", lines, err, want)
		}
		if err != nil && !isInvalid(err) {
			t.Fatalf("refusal %v is not ErrInvalid", err)
		}
	})
}

// TestValidateLinesQuantityBoundsProp: with everything else valid, a quantity is accepted exactly within 1..MaxLineQuantity.
func TestValidateLinesQuantityBoundsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		q := rapid.OneOf(rapid.SampledFrom([]int{-1, 0, 1, 2, MaxLineQuantity - 1, MaxLineQuantity, MaxLineQuantity + 1, MaxLineQuantity + 2}), rapid.Int()).Draw(t, "qty")
		lines := []Line{{CatalogItemID: "ok", Quantity: 5}, {CatalogItemID: "x", Quantity: q}}
		if err := ValidateLines(lines); (err == nil) != (q >= 1 && q <= MaxLineQuantity) {
			t.Fatalf("quantity %d: err = %v", q, err)
		}
	})
}

// TestValidateLinesCapProp: the number of distinct lines is capped at MaxCartLines, the empty cart is valid.
func TestValidateLinesCapProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, MaxCartLines+10).Draw(t, "n")
		lines := make([]Line, n)
		for i := range lines {
			lines[i] = Line{CatalogItemID: fmt.Sprintf("i%d", i), Quantity: 1}
		}
		if err := ValidateLines(lines); (err == nil) != (n <= MaxCartLines) {
			t.Fatalf("%d distinct lines: err = %v", n, err)
		}
	})
}

func isInvalid(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), ErrInvalid.Error())
}

// TestReorderLinesMatchesItsModelProp: the plan merges an order's lines per item in first-appearance order, ignores
// lines without a positive quantity, cuts to MaxCartLines (Dropped counts the rest) and caps quantities at
// MaxLineQuantity (Capped names those items); the result is always a valid cart, the input is untouched.
func TestReorderLinesMatchesItsModelProp(t *testing.T) {
	rapid.Check(t, checkReorderLinesMatchesItsModelProp)
}

func checkReorderLinesMatchesItsModelProp(t *rapid.T) {
	in := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) Line {
		return Line{
			CatalogItemID: fmt.Sprintf("i%d", rapid.IntRange(0, 79).Draw(t, "item")),
			Quantity:      rapid.IntRange(-3, 120).Draw(t, "qty"),
		}
	}), 0, 150).Draw(t, "order")
	before := slices.Clone(in)

	var order []string
	sum := map[string]int{}
	for _, l := range in {
		if l.Quantity < 1 {
			continue
		}
		if _, ok := sum[l.CatalogItemID]; !ok {
			order = append(order, l.CatalogItemID)
		}
		sum[l.CatalogItemID] += l.Quantity
	}
	kept := order[:min(len(order), MaxCartLines)]

	plan := ReorderLines(in)
	if !slices.Equal(in, before) {
		t.Fatalf("the input was modified")
	}
	if plan.Lines == nil || len(plan.Lines) != len(kept) || plan.Dropped != len(order)-len(kept) {
		t.Fatalf("plan %+v for %d distinct items", plan, len(order))
	}
	var capped []string
	for i, l := range plan.Lines {
		if l.CatalogItemID != kept[i] || l.Quantity != min(sum[kept[i]], MaxLineQuantity) {
			t.Fatalf("line %d = %+v, want %s x%d", i, l, kept[i], min(sum[kept[i]], MaxLineQuantity))
		}
		if sum[kept[i]] > MaxLineQuantity {
			capped = append(capped, kept[i])
		}
	}
	if !slices.Equal(plan.Capped, capped) {
		t.Fatalf("Capped = %v, want %v", plan.Capped, capped)
	}
	if err := ValidateLines(plan.Lines); err != nil {
		t.Fatalf("the plan is not a valid cart: %v", err)
	}
}

// TestUnavailableReasonProp: not found beats not purchasable beats out of stock; "" exactly when the product can be bought.
func TestUnavailableReasonProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		found, stock, buy := rapid.Bool().Draw(t, "found"), rapid.Bool().Draw(t, "stock"), rapid.Bool().Draw(t, "buy")
		got := UnavailableReason(found, stock, buy)
		want := ""
		switch {
		case !found:
			want = ReasonProductNotFound
		case !buy:
			want = ReasonNotPurchasable
		case !stock:
			want = ReasonOutOfStock
		}
		if got != want {
			t.Fatalf("UnavailableReason(%v,%v,%v) = %q, want %q", found, stock, buy, got, want)
		}
	})
}

// TestPriceAdjustedProp: false when either price is unknown, otherwise exactly when the prices differ.
func TestPriceAdjustedProp(t *testing.T) {
	price := rapid.Custom(func(t *rapid.T) Price {
		return Price{AmountMinor: rapid.Int64Range(0, 3).Draw(t, "amount"), Currency: rapid.SampledFrom([]string{"USD", "EUR"}).Draw(t, "cur")}
	})
	rapid.Check(t, func(t *rapid.T) {
		e, l := rapid.Ptr(price, true).Draw(t, "effective"), rapid.Ptr(price, true).Draw(t, "list")
		want := e != nil && l != nil && *e != *l
		if got := PriceAdjusted(e, l); got != want {
			t.Fatalf("PriceAdjusted(%v, %v) = %v", e, l, got)
		}
	})
}

func pbtOffers() *rapid.Generator[[]OfferCandidate] {
	day := rapid.SampledFrom([]string{"2026-01-01", "2026-01-02", "2026-01-03", "", "soon", "2026-13-40"})
	one := rapid.Custom(func(t *rapid.T) OfferCandidate {
		return OfferCandidate{
			GroupNo:     rapid.IntRange(1, 2).Draw(t, "group"),
			Tier:        rapid.SampledFrom([]string{"SAME_DAY", "NEXT_DAY", "TWO_DAY", "STANDARD", "CONSOLIDATED", "TELEPORT"}).Draw(t, "tier"),
			EarliestDay: day.Draw(t, "earliest"),
			LatestDay:   day.Draw(t, "latest"),
			ChargeMinor: rapid.Int64Range(0, 2).Draw(t, "charge"),
			ChargeKnown: rapid.Bool().Draw(t, "known"),
		}
	})
	return rapid.Custom(func(t *rapid.T) []OfferCandidate {
		offers := rapid.SliceOfN(one, 0, 12).Draw(t, "offers")
		for i := range offers {
			offers[i].OfferID = fmt.Sprintf("o%02d", i)
		}
		return offers
	})
}

// pbtDayKey is an independent reading of the ranking's day order: a readable day by its instant, an unreadable one last.
func pbtDayKey(s string) (unreadable int, at int64) {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		return 1, 0
	}
	return 0, d.Unix()
}

func pbtRankKey(o OfferCandidate) []int64 {
	e0, e1 := pbtDayKey(o.EarliestDay)
	l0, l1 := pbtDayKey(o.LatestDay)
	unknown, charge := int64(0), o.ChargeMinor
	if !o.ChargeKnown {
		unknown, charge = 1, 0
	}
	speed := int64(5)
	if i := slices.Index([]string{"SAME_DAY", "NEXT_DAY", "TWO_DAY", "STANDARD", "CONSOLIDATED"}, o.Tier); i >= 0 {
		speed = int64(i)
	}
	var id int64
	_, _ = fmt.Sscanf(o.OfferID, "o%d", &id)
	return []int64{int64(e0), e1, unknown, charge, int64(l0), l1, speed, id}
}

// TestRankOffersIsATotalDeterministicOrderProp: the ranking is a permutation of the input numbered 1..n, ordered by
// (earliest day, known charge before unknown then lowest, latest day, tier speed, offer id), independent of the order
// the offers arrive in, and it does not touch its input.
func TestRankOffersIsATotalDeterministicOrderProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		offers := pbtOffers().Draw(t, "offers")
		before := slices.Clone(offers)
		ranked := RankOffers(offers)
		if !slices.Equal(offers, before) {
			t.Fatalf("the input was reordered")
		}
		if len(ranked) != len(offers) {
			t.Fatalf("%d ranked of %d offers", len(ranked), len(offers))
		}
		seen := map[string]bool{}
		for i, r := range ranked {
			if r.Rank != i+1 || seen[r.OfferID] || !slices.Contains(offers, r.OfferCandidate) {
				t.Fatalf("rank %d: %+v is not a fresh input offer at position %d", r.Rank, r, i+1)
			}
			seen[r.OfferID] = true
			if i > 0 && slices.Compare(pbtRankKey(ranked[i-1].OfferCandidate), pbtRankKey(r.OfferCandidate)) >= 0 {
				t.Fatalf("%+v ranks before %+v against the ranking order", ranked[i-1].OfferCandidate, r.OfferCandidate)
			}
		}
		shuffled := rapid.Permutation(offers).Draw(t, "shuffled")
		if again := RankOffers(shuffled); !slices.Equal(again, ranked) {
			t.Fatalf("ranking depends on the arrival order:\n%+v\n%+v", ranked, again)
		}
	})
}

// TestAssessCheckoutProp: a cart goes to the shopper (requires_escalation, one info message) exactly when every
// fact says it is ready; a closed cart is not_open with its one error; otherwise it is incomplete with errors only,
// unique codes in the fixed order, and always at least one.
func pbtCartFacts(t *rapid.T) CartFacts {
	return CartFacts{
		Open: rapid.Bool().Draw(t, "open"), Lines: rapid.IntRange(0, 3).Draw(t, "lines"),
		DestinationSet: rapid.Bool().Draw(t, "dest"), QuoteIssued: rapid.Bool().Draw(t, "quote"),
		AllGroupsSelected: rapid.Bool().Draw(t, "selected"), NoOfferExpired: rapid.Bool().Draw(t, "fresh"), Ready: rapid.Bool().Draw(t, "ready"),
	}
}

func TestAssessCheckoutProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		f := pbtCartFacts(t)
		pbtCheckAssessment(t, f, AssessCheckout(f))
	})
}

func pbtAllFactsHold(f CartFacts) bool {
	return f.Lines > 0 && f.DestinationSet && f.QuoteIssued && f.AllGroupsSelected && f.NoOfferExpired && f.Ready
}

func pbtCheckAssessment(t *rapid.T, f CartFacts, a Assessment) {
	switch {
	case !f.Open:
		if a.Status != StatusNotOpen || len(a.Messages) != 1 || a.Messages[0].Code != "cart-not-open" || a.Messages[0].Type != MessageError {
			t.Fatalf("closed cart: %+v", a)
		}
	case pbtAllFactsHold(f):
		if a.Status != StatusRequiresEscalation || len(a.Messages) != 1 || a.Messages[0].Type != MessageInfo {
			t.Fatalf("ready cart %+v: %+v", f, a)
		}
	default:
		pbtCheckIncomplete(t, f, a)
	}
}

// pbtCheckIncomplete: an unready open cart has errors only, one per missing fact, in the fixed order.
func pbtCheckIncomplete(t *rapid.T, f CartFacts, a Assessment) {
	order := []string{"cart-empty", "destination-required", "delivery-quote-required", "delivery-selection-required", "delivery-offer-expired", "checkout-not-ready"}
	if a.Status != StatusIncomplete || len(a.Messages) == 0 {
		t.Fatalf("cart %+v is not ready but got %+v", f, a)
	}
	last := -1
	for _, m := range a.Messages {
		i := slices.Index(order, m.Code)
		if m.Type != MessageError || i <= last {
			t.Fatalf("message %+v out of order or not an error in %+v", m, a)
		}
		last = i
	}
}

func pbtBase() *rapid.Generator[string] {
	return rapid.StringMatching(`https?://[a-z]{1,8}(\.[a-z]{2,3})?(:[0-9]{2,4})?(/[a-z0-9]{1,5}){0,2}/{0,2}`)
}

// TestContinueURLProp: for a valid web base the hand-off link keeps the base's scheme, host and path, points to the
// checkout page when the cart is ready and to the cart page otherwise, carries the cart id as its only query
// parameter, and is empty only for a cart that is no longer open.
func TestContinueURLProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		base := pbtBase().Draw(t, "base")
		if !ValidWebBase(base) {
			t.Fatalf("the generator made an invalid base %q", base)
		}
		status := rapid.SampledFrom([]string{StatusIncomplete, StatusRequiresEscalation, StatusNotOpen, "anything"}).Draw(t, "status")
		cart := rapid.String().Draw(t, "cart")
		link := ContinueURL(base, status, cart)
		if status == StatusNotOpen {
			if link != "" {
				t.Fatalf("a closed cart got the link %q", link)
			}
			return
		}
		u, err := url.Parse(link)
		b, _ := url.Parse(base)
		if err != nil {
			t.Fatalf("link %q does not parse: %v", link, err)
		}
		page := "/cart"
		if status == StatusRequiresEscalation {
			page = "/checkout"
		}
		if u.Scheme != b.Scheme || u.Host != b.Host || u.Path != strings.TrimRight(b.Path, "/")+page || u.Fragment != "" || u.User != nil {
			t.Fatalf("link %q does not continue base %q on %s", link, base, page)
		}
		if q := u.Query(); len(q) != 1 || q.Get("cartId") != cart {
			t.Fatalf("link %q does not carry exactly cartId=%q", link, cart)
		}
	})
}

// TestValidWebBaseRefusesRedirectingPartsProp: user info, a query or a fragment appended to a valid base make it invalid.
func TestValidWebBaseRefusesRedirectingPartsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		base := pbtBase().Draw(t, "base")
		for _, bad := range []string{
			strings.Replace(base, "://", "://user@", 1),
			base + "?next=x",
			base + "#frag",
			base + "?",
			"ftp" + strings.TrimPrefix(strings.TrimPrefix(base, "https"), "http"),
		} {
			if ValidWebBase(bad) {
				t.Fatalf("ValidWebBase(%q) accepted a redirecting base", bad)
			}
		}
	})
}

// TestPostalPrefixOfProp: the prefix is the first three ASCII letters or digits of the code, upper-cased; fewer than
// three and there is none; a prefix is its own prefix.
func TestPostalPrefixOfProp(t *testing.T) { rapid.Check(t, checkPostalPrefixOfProp) }

func checkPostalPrefixOfProp(t *rapid.T) {
	code := rapid.OneOf(rapid.String(), rapid.StringMatching(`[a-zA-Z0-9 .-]{0,12}`)).Draw(t, "code")
	var kept []byte
	for i := 0; i < len(code); i++ {
		if c := code[i]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			kept = append(kept, c)
		}
	}
	got, ok := PostalPrefixOf(code)
	if ok != (len(kept) >= PostalPrefixLength) {
		t.Fatalf("PostalPrefixOf(%q) ok = %v with %d usable characters", code, ok, len(kept))
	}
	if !ok {
		if got != "" {
			t.Fatalf("no prefix but %q", got)
		}
		return
	}
	if want := strings.ToUpper(string(kept[:PostalPrefixLength])); got != want {
		t.Fatalf("PostalPrefixOf(%q) = %q, want %q", code, got, want)
	}
	if again, ok := PostalPrefixOf(got); !ok || again != got {
		t.Fatalf("prefix %q is not stable: %q", got, again)
	}
}

// pbtLuhnNumber draws 13..19 digits ending in the Luhn check digit.
func pbtLuhnNumber(t *rapid.T) []int {
	n := rapid.IntRange(13, 19).Draw(t, "digits")
	ds := make([]int, n)
	for i := 0; i < n-1; i++ {
		ds[i] = rapid.IntRange(0, 9).Draw(t, "d")
	}
	for c := 0; c <= 9; c++ {
		ds[n-1] = c
		if pbtLuhn(ds) {
			return ds
		}
	}
	panic("no Luhn check digit")
}

func pbtLuhn(ds []int) bool {
	sum := 0
	for i := len(ds) - 1; i >= 0; i-- {
		d := ds[i]
		if (len(ds)-1-i)%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

func pbtDigits(ds []int, sep func() string) string {
	var b strings.Builder
	for _, d := range ds {
		b.WriteString(sep())
		b.WriteByte(byte('0' + d))
	}
	return b.String()
}

// TestLooksLikeCardNumberProp: every Luhn-valid 13..19 digit number is recognised, with spaces and dashes between
// the digits; changing one digit, dropping or adding digits beyond the range, or any other character, is not.
func TestLooksLikeCardNumberProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ds := pbtLuhnNumber(t)
		sep := func() string { return rapid.SampledFrom([]string{"", "", " ", "-"}).Draw(t, "sep") }
		if s := pbtDigits(ds, sep); !LooksLikeCardNumber(s) {
			t.Fatalf("LooksLikeCardNumber(%q) = false for a Luhn-valid number", s)
		}
		i := rapid.IntRange(0, len(ds)-1).Draw(t, "pos")
		bad := slices.Clone(ds)
		bad[i] = (bad[i] + rapid.IntRange(1, 9).Draw(t, "delta")) % 10
		if s := pbtDigits(bad, sep); LooksLikeCardNumber(s) {
			t.Fatalf("LooksLikeCardNumber(%q) accepted a number that fails Luhn", s)
		}
		if s := pbtDigits(ds, func() string { return "" }) + "x"; LooksLikeCardNumber(s) {
			t.Fatalf("LooksLikeCardNumber(%q) accepted a letter", s)
		}
		if s := pbtDigits(ds[:12], func() string { return "" }); LooksLikeCardNumber(s) {
			t.Fatalf("LooksLikeCardNumber(%q) accepted 12 digits", s)
		}
	})
}

// TestIsCardFieldNameIgnoresCaseProp: every card key is recognised in any letter case, and a name that is not one is not.
func TestIsCardFieldNameIgnoresCaseProp(t *testing.T) {
	names := []string{"pan", "cardnumber", "card_number", "cvc", "cvv", "cvc2", "securitycode", "security_code", "expiry", "expirymonth", "expiryyear", "cardholder"}
	rapid.Check(t, func(t *rapid.T) {
		name := rapid.SampledFrom(names).Draw(t, "name")
		var b strings.Builder
		for _, r := range name {
			if rapid.Bool().Draw(t, "upper") {
				r = []rune(strings.ToUpper(string(r)))[0]
			}
			b.WriteRune(r)
		}
		if !IsCardFieldName(b.String()) {
			t.Fatalf("IsCardFieldName(%q) = false", b.String())
		}
		other := rapid.String().Draw(t, "other")
		if want := slices.Contains(names, strings.ToLower(other)); IsCardFieldName(other) != want {
			t.Fatalf("IsCardFieldName(%q) = %v", other, !want)
		}
		for _, ok := range []string{"paymentMethodToken", "token", "panel", "cvvs", ""} {
			if IsCardFieldName(ok) {
				t.Fatalf("IsCardFieldName(%q) = true", ok)
			}
		}
	})
}

// pbtInstantiate fills the "{}" segments of a route template with ids.
func pbtInstantiate(t *rapid.T, tpl string) (method, path string) {
	method, path, _ = strings.Cut(tpl, " ")
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if s == "{}" {
			segs[i] = pbtID().Draw(t, "id")
		}
	}
	return method, strings.Join(segs, "/")
}

// TestAllowlistProp: every listed route is allowed when its ids are valid, for its own service only; a route with
// an extra segment, a different method, or a path-altering id is refused.
func TestAllowlistProp(t *testing.T) {
	var all []Call
	for s, tpls := range AllowedRoutes() {
		for _, tpl := range tpls {
			all = append(all, Call{Service: s, Method: tpl})
		}
	}
	slices.SortFunc(all, func(a, b Call) int { return strings.Compare(string(a.Service)+a.Method, string(b.Service)+b.Method) })
	rapid.Check(t, func(t *rapid.T) {
		base := rapid.SampledFrom(all).Draw(t, "route")
		method, path := pbtInstantiate(t, base.Method)
		c := Call{Service: base.Service, Method: method, Path: path}
		if !Allowed(c) {
			t.Fatalf("%+v is on the allowlist but refused", c)
		}
		owners := 0
		for _, s := range Services() {
			if Allowed(Call{Service: s, Method: method, Path: path}) {
				owners++
			}
		}
		if owners != 1 {
			t.Fatalf("%s %s is allowed for %d services, want exactly its own", method, path, owners)
		}
		pbtCheckRouteShape(t, c, base.Method)
	})
}

// TestAllowedRoutesIsACopyProp: editing what AllowedRoutes returns does not edit the allowlist.
func TestAllowedRoutesIsACopyProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		routes := AllowedRoutes()
		s := rapid.SampledFrom(Services()).Draw(t, "service")
		routes[s][0] = "DELETE /everything"
		routes[s] = append(routes[s], "DELETE /more")
		if Allowed(Call{Service: s, Method: "DELETE", Path: "/everything"}) || slices.Contains(AllowedRoutes()[s], "DELETE /everything") {
			t.Fatalf("the allowlist was edited through the returned copy")
		}
	})
}

// TestBudgetsProp: For gives each class its own budget and an unknown class the command budget; Validate refuses
// exactly the budgets with a non-positive class.
func TestBudgetsProp(t *testing.T) {
	d := rapid.Custom(func(t *rapid.T) time.Duration {
		return time.Duration(rapid.Int64Range(-2, 5).Draw(t, "d")) * time.Second
	})
	rapid.Check(t, func(t *rapid.T) {
		b := Budgets{Query: d.Draw(t, "q"), Command: d.Draw(t, "c"), Confirm: d.Draw(t, "f")}
		if b.For(Query) != b.Query || b.For(Command) != b.Command || b.For(Confirm) != b.Confirm || b.For(Class(rapid.IntRange(3, 99).Draw(t, "class"))) != b.Command {
			t.Fatalf("For maps a class to the wrong budget: %+v", b)
		}
		if ok := b.Query > 0 && b.Command > 0 && b.Confirm > 0; (b.Validate() == nil) != ok {
			t.Fatalf("Validate(%+v) = %v", b, b.Validate())
		}
	})
}

// TestReplyOKIsExactlyTheSuccessClassProp: OK is true for 200..299 and for nothing else.
func TestReplyOKIsExactlyTheSuccessClassProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.IntRange(-5, 1100).Draw(t, "status")
		if got := (Reply{Status: s}).OK(); got != (s >= 200 && s <= 299) {
			t.Fatalf("Reply{%d}.OK() = %v", s, got)
		}
	})
}

// pbtCheckRouteShape: a listed route refuses a longer path, another method and an id that alters the path.
func pbtCheckRouteShape(t *rapid.T, c Call, tpl string) {
	if Allowed(Call{Service: c.Service, Method: c.Method, Path: c.Path + "/a/b/c/d/e/f"}) || Allowed(Call{Service: c.Service, Method: c.Method, Path: c.Path + "/"}) {
		t.Fatalf("%s accepts a longer path", c.Path)
	}
	if c.Method != "TRACE" && Allowed(Call{Service: c.Service, Method: "TRACE", Path: c.Path}) {
		t.Fatalf("%s accepts TRACE", c.Path)
	}
	if !strings.Contains(tpl, "{}") {
		return
	}
	segs := strings.Split(c.Path, "/")
	j := slices.Index(strings.Split(strings.Split(tpl, " ")[1], "/"), "{}")
	segs[j] = rapid.SampledFrom([]string{"..", ".", "a%2Fb", "a:b", "", "a b", "-x", "a/b", "a?b"}).Draw(t, "badID")
	if Allowed(Call{Service: c.Service, Method: c.Method, Path: strings.Join(segs, "/")}) {
		t.Fatalf("an id of %q reaches the upstream path", segs[j])
	}
}
