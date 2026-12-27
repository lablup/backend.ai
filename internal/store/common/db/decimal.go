package db

import "strings"

// TrimDecimal takes the trailing zeros of the fraction off a decimal text, as the API answers a
// quantity.
func TrimDecimal(text string) string {
	if !strings.Contains(text, ".") {
		return text
	}
	return strings.TrimRight(strings.TrimRight(text, "0"), ".")
}
