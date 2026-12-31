package migration

import (
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	pgquery "github.com/wasilibs/go-pgquery"
)

// sqlToken is a token of a SQL text; a comment is not one.
type sqlToken struct {
	kind pg.Token
	text string
}

func tokens(src string) ([]sqlToken, error) {
	scanned, err := pgquery.Scan(src)
	if err != nil {
		return nil, err
	}
	out := make([]sqlToken, 0, len(scanned.GetTokens()))
	for _, t := range scanned.GetTokens() {
		if t.GetToken() == pg.Token_SQL_COMMENT || t.GetToken() == pg.Token_C_COMMENT {
			continue
		}
		out = append(out, sqlToken{t.GetToken(), src[t.GetStart():t.GetEnd()]})
	}
	return out, nil
}

// canonical joins the tokens of src with a space, so comments and whitespace do not change it.
// A dollar quoted body (a function, a DO block) is treated the same way.
func canonical(src string) (string, error) {
	toks, err := tokens(src)
	if err != nil {
		return "", err
	}
	texts := make([]string, len(toks))
	for i, t := range toks {
		texts[i] = t.text
		if t.kind != pg.Token_SCONST || !strings.HasPrefix(t.text, "$") {
			continue
		}
		if body, err := canonical(unquote(t.text)); err == nil {
			texts[i] = "$$ " + body + " $$"
		}
	}
	return strings.Join(texts, " "), nil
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

// identifiers returns the names a text of tokens may refer to: the identifiers, the keywords
// and the words of the string constants, a quoted one without its quotes.
func identifiers(toks []sqlToken) []string {
	var out []string
	for _, t := range toks {
		switch {
		case t.kind == pg.Token_SCONST:
			if inner, err := tokens(unquote(t.text)); err == nil {
				out = append(out, identifiers(inner)...)
			}
		case strings.HasPrefix(t.text, `"`):
			out = append(out, strings.Trim(t.text, `"`))
		default:
			out = append(out, strings.ToLower(t.text))
		}
	}
	return out
}

// isWord reports whether one of the tokens is the word, outside a string constant.
func isWord(toks []sqlToken, word string) bool {
	return slices.ContainsFunc(toks, func(t sqlToken) bool { return strings.EqualFold(t.text, word) })
}

// calls returns the names followed by `(`, with the schema pg_temp, in the string constants
// too.
func calls(toks []sqlToken) []string {
	var out []string
	for i, t := range toks {
		if t.kind == pg.Token_SCONST {
			if inner, err := tokens(unquote(t.text)); err == nil {
				out = append(out, calls(inner)...)
			}
		}
		if i == 0 || t.text != "(" {
			continue
		}
		name := strings.ToLower(strings.Trim(toks[i-1].text, `"`))
		if i > 2 && toks[i-2].text == "." && strings.EqualFold(toks[i-3].text, "pg_temp") {
			name = "pg_temp." + name
		}
		out = append(out, name)
	}
	return out
}
