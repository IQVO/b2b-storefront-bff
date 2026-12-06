package composition

import "testing"

func TestPostalPrefixOf(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"78701", "787", true},
		{"787", "787", true},
		{"sw1a 1aa", "SW1", true},
		{" 01-310 ", "013", true},
		{"a-b c", "ABC", true},
		{"zz9", "ZZ9", true},
		{"AZaz09", "AZA", true},
		{"78", "", false},
		{"", "", false},
		{"--  ", "", false},
		{"\u00e9\u00e8\u00e0 12", "", false},
		{"@[`{ 12", "", false},
		{"/:0", "", false},
		{"0az", "0AZ", true},
		{"9Zz", "9ZZ", true},
		{"Az9", "AZ9", true},
		{"{a`", "", false},
		{"@A[", "", false},
	}
	for _, c := range cases {
		got, ok := PostalPrefixOf(c.in)
		if got != c.want || ok != c.wantOK {
			t.Errorf("PostalPrefixOf(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.wantOK)
		}
	}
}
