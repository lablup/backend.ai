package main

import (
	"fmt"
	"strconv"
	"strings"
)

// schemaReport is the result of the upgrade of one schema.
type schemaReport struct {
	kind schemaKind
	// rows is the number of rows of the data whose wants were checked.
	rows       int
	mismatches []string
	logins     []loginResult
}

// loginResult is a login and what the Manager answered.
type loginResult struct{ want, got loginCase }

func (r schemaReport) failedLogins() int {
	var n int
	for _, l := range r.logins {
		if l.got != l.want {
			n++
		}
	}
	return n
}

// write adds the text of r to b. err is what ended the upgrade of the schema.
func (r schemaReport) write(b *strings.Builder, err error) {
	fmt.Fprintf(b, "\n# schema %s\n", r.kind)
	fmt.Fprintf(b, "\n## values: %d rows checked, %d differences\n", r.rows, len(r.mismatches))
	for _, m := range r.mismatches {
		fmt.Fprintln(b, m)
	}
	fmt.Fprintf(b, "\n## logins: %d, %d not as wanted\n", len(r.logins), r.failedLogins())
	for _, l := range r.logins {
		fmt.Fprintf(b, "%s\t%s", l.got.user, answer(l.got))
		if l.got != l.want {
			fmt.Fprintf(b, "\twant %s", answer(l.want))
		}
		b.WriteString("\n")
	}
	if err != nil {
		fmt.Fprintf(b, "\nfailed: %v\n", err)
	}
}

func answer(c loginCase) string {
	return strings.TrimSpace(strconv.Itoa(c.status) + " " + c.step)
}
