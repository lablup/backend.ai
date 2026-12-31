package migration

import (
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	pgquery "github.com/wasilibs/go-pgquery"
)

// scanned is the text of a statement without its comments and extra space, and the names it
// may refer to: identifiers and keywords, those in string constants (a function body) too.
type scanned struct {
	text  string
	names []string
}

func scan(src string) (scanned, error) {
	result, err := pgquery.Scan(src)
	if err != nil {
		return scanned{}, err
	}
	var texts, names []string
	for _, t := range result.GetTokens() {
		if t.GetToken() == pg.Token_SQL_COMMENT || t.GetToken() == pg.Token_C_COMMENT {
			continue
		}
		text := src[t.GetStart():t.GetEnd()]
		texts = append(texts, text)
		if t.GetToken() == pg.Token_SCONST {
			// A constant that is not SQL has no names.
			if inner, err := scan(unquote(text)); err == nil {
				names = append(names, inner.names...)
			}
			continue
		}
		names = append(names, strings.ToLower(strings.Trim(text, `"`)))
	}
	return scanned{strings.Join(texts, " "), names}, nil
}

// unquote returns the content of a string constant: '...' or $tag$...$tag$.
func unquote(s string) string {
	if tag, _, ok := strings.Cut(strings.TrimPrefix(s, "$"), "$"); ok && strings.HasPrefix(s, "$") {
		quote := "$" + tag + "$"
		return strings.TrimSuffix(strings.TrimPrefix(s, quote), quote)
	}
	_, body, _ := strings.Cut(s, "'")
	return strings.ReplaceAll(strings.TrimSuffix(body, "'"), "''", "'")
}
