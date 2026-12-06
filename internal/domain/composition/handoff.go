package composition

import (
	"net/url"
	"strings"
)

// ContinueURL is where the shopper continues a prepared cart on the web
// storefront, for the hand-off of an agent checkout: the checkout page when
// the cart is ready, the cart page otherwise (so the shopper can fix what is
// missing). There is none for a cart that is no longer open. base is the
// storefront's absolute http(s) URL; the cart id travels as a query parameter,
// the only state the link carries.
func ContinueURL(base, status, cartID string) string {
	page := "/cart"
	switch status {
	case StatusNotOpen:
		return ""
	case StatusRequiresEscalation:
		page = "/checkout"
	}
	return strings.TrimRight(base, "/") + page + "?" + url.Values{"cartId": {cartID}}.Encode()
}

// ValidWebBase reports whether s is an absolute http(s) URL with a host and
// nothing that could redirect the hand-off: no user info, query or fragment.
func ValidWebBase(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery
}
