package export

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Table is the header and the rows of an export of items of type T: the entity's fields in the
// order of the request.
type Table[T any] interface {
	// Header is the name of each column.
	Header() []string
	// Row is the cells of an item, in the order of Header.
	Row(item T) []string
}

// formulaStarts are the characters a spreadsheet application reads as the start of a formula, in
// the ASCII and the full-width forms.
const formulaStarts = "=+-@＝＋－＠"

// Text is the cell of a string. A cell a spreadsheet application would read as a formula gets a
// leading single quote, so it is shown as text: one that starts with a tab or a carriage return, or
// whose first character after the leading white space is one of formulaStarts. Every string column
// goes through Text, whoever wrote the value.
func Text(s string) string {
	if s == "" {
		return s
	}
	if s[0] == '\t' || s[0] == '\r' {
		return "'" + s
	}
	first := strings.TrimLeftFunc(s, unicode.IsSpace)
	if first != "" {
		if r, _ := utf8.DecodeRuneInString(first); strings.ContainsRune(formulaStarts, r) {
			return "'" + s
		}
	}
	return s
}

// OptText is Text of a nullable string; NULL is the empty cell.
func OptText(s *string) string {
	if s == nil {
		return ""
	}
	return Text(*s)
}

// Bool is the cell of a boolean: true or false.
func Bool(b bool) string { return strconv.FormatBool(b) }

// Int is the cell of an integer.
func Int[N ~int | ~int32 | ~int64](n N) string { return strconv.FormatInt(int64(n), 10) }

// Time is the cell of a time: RFC 3339 in UTC.
func Time(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// OptTime is Time of a nullable time; NULL is the empty cell.
func OptTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return Time(*t)
}

// UUID is the cell of an id.
func UUID(id uuid.UUID) string { return id.String() }

// OptUUID is UUID of a nullable id; NULL is the empty cell.
func OptUUID(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}
