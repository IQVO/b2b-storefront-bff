package composition

import "testing"

func TestContinueURL(t *testing.T) {
	cases := []struct {
		base, status, cart, want string
	}{
		{"https://shop.example", StatusRequiresEscalation, "cart-7701", "https://shop.example/checkout?cartId=cart-7701"},
		{"https://shop.example/", StatusRequiresEscalation, "cart-7701", "https://shop.example/checkout?cartId=cart-7701"},
		{"https://shop.example/store///", StatusIncomplete, "c.1", "https://shop.example/store/cart?cartId=c.1"},
		{"http://localhost:8081", StatusIncomplete, "c1", "http://localhost:8081/cart?cartId=c1"},
		{"https://shop.example", StatusNotOpen, "c1", ""},
		{"https://shop.example", "unknown", "c1", "https://shop.example/cart?cartId=c1"},
	}
	for _, c := range cases {
		if got := ContinueURL(c.base, c.status, c.cart); got != c.want {
			t.Errorf("ContinueURL(%q, %q, %q) = %q, want %q", c.base, c.status, c.cart, got, c.want)
		}
	}
}

func TestValidWebBase(t *testing.T) {
	cases := map[string]bool{
		"https://shop.example":         true,
		"http://localhost:8081":        true,
		"https://shop.example/store":   true,
		"":                             false,
		"shop.example":                 false,
		"/relative":                    false,
		"ftp://shop.example":           false,
		"https://":                     false,
		"https://user:pw@shop.example": false,
		"https://shop.example?x=1":     false,
		"https://shop.example/#frag":   false,
		"https://shop.example/?":       false,
		"https://[::1":                 false,
	}
	for in, want := range cases {
		if got := ValidWebBase(in); got != want {
			t.Errorf("ValidWebBase(%q) = %v, want %v", in, got, want)
		}
	}
}
