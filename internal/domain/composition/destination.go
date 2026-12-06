package composition

import "strings"

// PostalPrefixLength is the length of the network's destination postal prefix:
// the retail network keys every delivery quote by the first three characters of
// the normalised postal code, never by the full code and never by an address.
const PostalPrefixLength = 3

// PostalPrefixOf reduces a postal code to the network's destination prefix:
// upper-case ASCII letters and digits only, the first PostalPrefixLength of
// them. ok is false when fewer remain, so a code that cannot name a delivery
// area is refused instead of guessed.
func PostalPrefixOf(postalCode string) (prefix string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(postalCode) && b.Len() < PostalPrefixLength; i++ {
		c := postalCode[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
		}
	}
	if b.Len() < PostalPrefixLength {
		return "", false
	}
	return b.String(), true
}
