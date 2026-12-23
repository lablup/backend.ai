package metric

import (
	"fmt"
	"slices"
)

// Attach adds the conditions to the matchers of one series selector and returns them: a condition
// whose text is already there is not added twice, and every other matcher stays, so the series
// must satisfy both. It is the one rule by which the server adds conditions to PromQL. M is the
// matcher of the parser, which the domain does not import.
func Attach[M fmt.Stringer](have, conditions []M) []M {
	for _, c := range conditions {
		text := c.String()
		if !slices.ContainsFunc(have, func(m M) bool { return m.String() == text }) {
			have = append(have, c)
		}
	}
	return have
}
