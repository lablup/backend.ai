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

// identifiers returns the names a text of tokens may refer to: the identifiers and the
// keywords, a quoted one without its quotes.
func identifiers(toks []sqlToken) []string {
	var out []string
	for _, t := range toks {
		switch {
		case t.kind == pg.Token_SCONST && strings.HasPrefix(t.text, "$"):
			if body, err := tokens(unquote(t.text)); err == nil {
				out = append(out, identifiers(body)...)
			}
		case strings.HasPrefix(t.text, `"`):
			out = append(out, strings.Trim(t.text, `"`))
		default:
			out = append(out, strings.ToLower(t.text))
		}
	}
	return out
}

// hasDynamicSQL reports whether a function body runs a text as SQL.
func hasDynamicSQL(toks []sqlToken) bool {
	return slices.Contains(identifiers(toks), "execute")
}

// ddlFinder looks for DDL on a lasting object in the body of a DO block or of a temporary
// function. temp is the names of the temporary objects of the file.
type ddlFinder struct {
	temp map[string]bool
}

// has reports whether body may run DDL. A text it cannot read counts as DDL.
func (f ddlFinder) has(body string) bool {
	toks, err := tokens(body)
	if err != nil {
		return true
	}
	words := make([]string, len(toks))
	for i, t := range toks {
		words[i] = strings.ToLower(t.text)
	}
	for i, word := range words {
		switch word {
		case "grant", "revoke":
			return true
		case "create", "alter", "drop":
			if f.lasting(words[i+1:]) {
				return true
			}
		case "execute":
			if f.executes(toks[i+1:]) {
				return true
			}
		}
	}
	return false
}

// lasting reports whether the words after CREATE, ALTER or DROP name a lasting object.
func (f ddlFinder) lasting(rest []string) bool {
	kinds := []string{
		"table", "index", "unique", "function", "procedure", "type", "view", "trigger", "sequence",
		"schema", "extension", "domain", "materialized", "or", "constraint",
	}
	if len(rest) == 0 || !slices.Contains(kinds, rest[0]) {
		return false // ON COMMIT DROP, DROP NOT NULL, a temporary object
	}
	fillers := append(kinds, "replace", "if", "not", "exists", "only")
	for _, word := range rest {
		if !slices.Contains(fillers, word) {
			return word != "pg_temp" && !f.temp[word]
		}
	}
	return true
}

// executes reports whether the text of an EXECUTE may be DDL. Only a string constant, alone
// or as the first argument of format, can be read.
func (f ddlFinder) executes(rest []sqlToken) bool {
	if len(rest) > 1 && strings.EqualFold(rest[0].text, "pg_catalog") && rest[1].text == "." {
		rest = rest[2:]
	}
	if len(rest) > 0 && strings.EqualFold(rest[0].text, "format") {
		rest = rest[1:]
		if len(rest) > 0 && rest[0].text == "(" {
			rest = rest[1:]
		}
	}
	if len(rest) == 0 || rest[0].kind != pg.Token_SCONST {
		return true
	}
	return f.has(unquote(rest[0].text))
}
