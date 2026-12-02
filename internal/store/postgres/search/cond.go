package search

import (
	"reflect"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
)

type condKind int

const (
	condNone condKind = iota
	condEq
	condMatch
	condAnd
	condOr
	condNot
	condExists
	condIsNull
)

// Cond is a condition tree over the columns of the Spec table. The zero value is no
// condition: it matches every row. A column is a schema.Column; a value is always
// a bind argument.
type Cond struct {
	kind  condKind
	col   schema.Column
	val   any
	str   query.StringFilter
	subs  []Cond
	child schema.Table
	join  schema.Column
	msg   string // set when the request built an invalid condition
}

func invalidCond(msg string) Cond { return Cond{msg: msg} }

// Eq matches the rows whose column equals v. A nil v, a nil pointer included, is an
// invalid condition: use IsNull.
func Eq(c schema.Column, v any) Cond {
	if rv := reflect.ValueOf(v); v == nil || (rv.Kind() == reflect.Pointer && rv.IsNil()) {
		return invalidCond("Eq of a nil value; use IsNull")
	}
	return Cond{kind: condEq, col: c, val: v}
}

// IsNull matches the rows whose column is NULL.
func IsNull(c schema.Column) Cond { return Cond{kind: condIsNull, col: c} }

// Match matches a string column with every operator set in f. An empty filter is an
// invalid condition.
func Match(c schema.Column, f query.StringFilter) Cond {
	if f == (query.StringFilter{}) {
		return invalidCond("Match with an empty filter")
	}
	return Cond{kind: condMatch, col: c, str: f}
}

// And matches the rows every condition matches. A zero Cond is dropped.
func And(cs ...Cond) Cond {
	subs := nonZero(cs)
	switch len(subs) {
	case 0:
		return Cond{}
	case 1:
		return subs[0]
	}
	return Cond{kind: condAnd, subs: subs}
}

// Or matches the rows any condition matches. An Or without a condition and an Or with a
// zero Cond are invalid conditions.
func Or(cs ...Cond) Cond {
	subs := nonZero(cs)
	if len(subs) != len(cs) || len(subs) == 0 {
		return invalidCond("Or with an empty condition")
	}
	if len(subs) == 1 {
		return subs[0]
	}
	return Cond{kind: condOr, subs: subs}
}

// Not matches the rows c does not match. Not of a zero Cond is an invalid condition.
func Not(c Cond) Cond {
	if c.kind == condNone && c.msg == "" {
		return invalidCond("Not of an empty condition")
	}
	return Cond{kind: condNot, subs: []Cond{c}}
}

// Exists matches the rows that have a row in child whose join column equals the id of
// the row, and where matches that child row. It is the base of a to-many nested filter.
// The where condition names the columns of child and holds no Exists.
func Exists(child schema.Table, join schema.Column, where Cond) Cond {
	return Cond{kind: condExists, child: child, join: join, subs: []Cond{where}}
}

func nonZero(cs []Cond) []Cond {
	out := make([]Cond, 0, len(cs))
	for _, c := range cs {
		if c.kind != condNone || c.msg != "" {
			out = append(out, c)
		}
	}
	return out
}

// condScope is the table a condition names columns of.
type condScope struct {
	table  schema.Table
	key    schema.Column // id column of the table, joined by Exists
	nested bool
	// invalid builds the bad-request error of a request that built an invalid condition.
	invalid func(format string, args ...any) error
}

type builder struct{ args []any }

func (b *builder) arg(v any) string {
	b.args = append(b.args, v)
	return "$" + strconv.Itoa(len(b.args))
}

// sql writes the condition. A zero Cond writes "".
func (c Cond) sql(b *builder, sc condScope) (string, error) {
	if c.msg != "" {
		return "", sc.invalid("%s", c.msg)
	}
	switch c.kind {
	case condNone:
		return "", nil
	case condEq:
		return ident(sc.table, c.col) + " = " + b.arg(c.val), nil
	case condIsNull:
		return ident(sc.table, c.col) + " IS NULL", nil
	case condMatch:
		return matchSQL(b, ident(sc.table, c.col), c.str), nil
	case condAnd, condOr:
		sep := " AND "
		if c.kind == condOr {
			sep = " OR "
		}
		parts := make([]string, 0, len(c.subs))
		for _, sub := range c.subs {
			p, err := sub.sql(b, sc)
			if err != nil {
				return "", err
			}
			parts = append(parts, p)
		}
		return "(" + strings.Join(parts, sep) + ")", nil
	case condNot:
		p, err := c.subs[0].sql(b, sc)
		if err != nil {
			return "", err
		}
		return "NOT (" + p + ")", nil
	case condExists:
		if sc.nested {
			return "", sc.invalid("Exists inside Exists is not supported")
		}
		out := "EXISTS (SELECT 1 FROM " + tableIdent(c.child) + " WHERE " +
			ident(c.child, c.join) + " = " + ident(sc.table, sc.key)
		where, err := c.subs[0].sql(b, condScope{table: c.child, nested: true, invalid: sc.invalid})
		if err != nil {
			return "", err
		}
		if where != "" {
			out += " AND " + where
		}
		return out + ")", nil
	}
	return "", sc.invalid("unknown condition")
}

func escapeLike(v string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
}

// matchSQL writes the operators of a StringFilter in a fixed order.
func matchSQL(b *builder, col string, f query.StringFilter) string {
	type op struct {
		v      *string
		verb   string
		prefix string
		suffix string
	}
	ops := []op{
		{f.Equals, "=", "", ""},
		{f.NotEquals, "<>", "", ""},
		{f.Contains, "LIKE", "%", "%"},
		{f.StartsWith, "LIKE", "", "%"},
		{f.EndsWith, "LIKE", "%", ""},
		{f.NotContains, "NOT LIKE", "%", "%"},
		{f.NotStartsWith, "NOT LIKE", "", "%"},
		{f.NotEndsWith, "NOT LIKE", "%", ""},
		{f.IEquals, "ILIKE", "", ""},
		{f.INotEquals, "NOT ILIKE", "", ""},
		{f.IContains, "ILIKE", "%", "%"},
		{f.IStartsWith, "ILIKE", "", "%"},
		{f.IEndsWith, "ILIKE", "%", ""},
		{f.INotContains, "NOT ILIKE", "%", "%"},
		{f.INotStartsWith, "NOT ILIKE", "", "%"},
		{f.INotEndsWith, "NOT ILIKE", "%", ""},
	}
	var parts []string
	for _, o := range ops {
		if o.v == nil {
			continue
		}
		v := *o.v
		if o.verb != "=" && o.verb != "<>" {
			v = o.prefix + escapeLike(v) + o.suffix
		}
		parts = append(parts, col+" "+o.verb+" "+b.arg(v))
	}
	return "(" + strings.Join(parts, " AND ") + ")"
}
