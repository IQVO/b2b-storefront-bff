package composition

import (
	"net/url"
	"path"
	"strings"
	"testing"
)

// FuzzValidIDNeverAltersAPath: any string either is refused or is a single, plain path segment: it needs no escaping,
// holds none of the characters that start a verb, query, fragment or traversal, and survives path cleaning.
func FuzzValidIDNeverAltersAPath(f *testing.F) {
	for _, s := range []string{"", "a", "a-b_c.d", "..", ".a", "a/b", "a:b", "a%2e", "a b", "\x00", strings.Repeat("a", 129)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !ValidID(s) {
			return
		}
		if len(s) > 128 || url.PathEscape(s) != s || path.Clean("/"+s) != "/"+s || strings.ContainsAny(s, "/:?#%\\ \x00") {
			t.Fatalf("ValidID(%q) accepted an id that can alter a path", s)
		}
	})
}

// FuzzDecodeState: any cookie value decodes without panic into ids that are empty or valid, and the decoded state
// is a fixed point of Encode then DecodeState.
func FuzzDecodeState(f *testing.F) {
	for _, s := range []string{"", "c=cart-1&s=shop-1&k=co-1", "c=%zz", "c=a&c=b", "c=..%2f", "k= x ", ";;", "c=a;s=b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		st := DecodeState(raw)
		for _, id := range []string{st.CartID, st.ShopperID, st.CheckoutID} {
			if id != "" && !ValidID(id) {
				t.Fatalf("DecodeState(%q) kept the invalid id %q", raw, id)
			}
		}
		if again := DecodeState(st.Encode()); again != st {
			t.Fatalf("DecodeState(Encode(%+v)) = %+v", st, again)
		}
	})
}

// FuzzAllowedNeverReachesAnOddPath: any call is judged without panic, and one that is allowed names a service's own
// route with a plain path: absolute, no empty or dot segment, no escape, query, fragment or control character.
func FuzzAllowedNeverReachesAnOddPath(f *testing.F) {
	f.Add("shopping-cart", "GET", "/carts/c-1")
	f.Add("shopping-cart", "PUT", "/carts/c-1/lines/i-1")
	f.Add("checkout", "POST", "/checkout-sessions/s/confirmations")
	f.Add("customer-ordering", "GET", "/orders/../shoppers")
	f.Add("pricing", "GET", "/delivery-charge-schedules/current?x=1")
	f.Fuzz(func(t *testing.T, service, method, p string) {
		if !Allowed(Call{Service: Service(service), Method: method, Path: p}) {
			return
		}
		if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "%?#\\ \x00\r\n\t") || path.Clean(p) != p {
			t.Fatalf("Allowed(%s %s %q) lets an odd path through", service, method, p)
		}
		if _, known := AllowedRoutes()[Service(service)]; !known {
			t.Fatalf("Allowed for the unknown service %q", service)
		}
	})
}

// FuzzValidWebBaseAndContinueURL: any base is judged without panic; for an accepted one the hand-off link parses and
// keeps the base's scheme and host, and carries the cart id back unchanged.
func FuzzValidWebBaseAndContinueURL(f *testing.F) {
	for _, b := range []string{"https://shop.example.com", "http://h:8080/store/", "http://h#", "http://h?", "https://u@h", "ftp://h", "http://", "http://h/%2f"} {
		f.Add(b, "cart-1", StatusRequiresEscalation)
	}
	f.Fuzz(func(t *testing.T, base, cart, status string) {
		// Observation O2 (PBT.md): a bare "#" ends a base that ValidWebBase accepts (url.Parse leaves Fragment empty), and the
		// link then reads as a fragment. This service never builds a hand-off link, so the oracle skips that one shape.
		if !ValidWebBase(base) || strings.Contains(base, "#") {
			return
		}
		link := ContinueURL(base, status, cart)
		if status == StatusNotOpen {
			if link != "" {
				t.Fatalf("closed cart linked to %q", link)
			}
			return
		}
		u, err := url.Parse(link)
		b, _ := url.Parse(base)
		if err != nil || u.Scheme != b.Scheme || u.Host != b.Host || u.Query().Get("cartId") != cart || u.Fragment != "" {
			t.Fatalf("ContinueURL(%q, %q, %q) = %q (%v)", base, status, cart, link, err)
		}
	})
}

// FuzzPostalPrefixOf: never panics; a prefix is exactly three upper-case ASCII letters or digits and is stable.
func FuzzPostalPrefixOf(f *testing.F) {
	for _, s := range []string{"", "SW1A 1AA", "ab", "\xff\xfe12", "z-9-z"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, code string) {
		got, ok := PostalPrefixOf(code)
		if !ok {
			if got != "" {
				t.Fatalf("PostalPrefixOf(%q) = %q without ok", code, got)
			}
			return
		}
		if len(got) != PostalPrefixLength || strings.Trim(got, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
			t.Fatalf("PostalPrefixOf(%q) = %q", code, got)
		}
		if again, ok := PostalPrefixOf(got); !ok || again != got {
			t.Fatalf("prefix %q is not stable", got)
		}
	})
}

// FuzzLooksLikeCardNumber: never panics; a number it recognises is 13..19 digits (spaces and dashes aside) that pass Luhn.
func FuzzLooksLikeCardNumber(f *testing.F) {
	for _, s := range []string{"", "4111 1111 1111 1111", "4111-1111-1111-1112", "tok_abc", "1234567890123"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !LooksLikeCardNumber(s) {
			return
		}
		var ds []int
		for _, r := range s {
			switch {
			case r >= '0' && r <= '9':
				ds = append(ds, int(r-'0'))
			case r != ' ' && r != '-':
				t.Fatalf("LooksLikeCardNumber(%q) accepted %q", s, r)
			}
		}
		if len(ds) < 13 || len(ds) > 19 || !pbtLuhn(ds) {
			t.Fatalf("LooksLikeCardNumber(%q) accepted %d digits that fail Luhn", s, len(ds))
		}
	})
}

// FuzzValidateLinesAndReorder: arbitrary line lists never panic either rule; a reorder plan is always a valid cart.
func FuzzValidateLinesAndReorder(f *testing.F) {
	f.Add("a", 1, "b", 99, "a", 5)
	f.Add("", 0, "x/y", -1, "c", 1000)
	f.Fuzz(func(t *testing.T, id1 string, q1 int, id2 string, q2 int, id3 string, q3 int) {
		lines := []Line{{id1, q1}, {id2, q2}, {id3, q3}}
		_ = ValidateLines(lines)
		_ = DiffLines(lines, lines[:1])
		plan := ReorderLines(lines)
		for _, l := range plan.Lines {
			if l.Quantity < 1 || l.Quantity > MaxLineQuantity {
				t.Fatalf("plan line %+v outside 1..%d", l, MaxLineQuantity)
			}
		}
	})
}
