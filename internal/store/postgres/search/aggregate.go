package search

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
)

// DefaultMaxGroupBy is the number of group fields of a Spec that sets no WithMaxGroupBy.
const DefaultMaxGroupBy = 2

type groupKind int

const (
	textGroup groupKind = iota
	timeGroup
)

// Group is one group field of an aggregate: a column of the Spec table. Build it with
// TextGroup or TimeGroup.
type Group struct {
	col      schema.AnyCol
	kind     groupKind
	interval query.Interval
	timezone string
}

// TextGroup groups by the value of a string or an enum column.
func TextGroup(c schema.Col[string]) Group { return Group{col: c, kind: textGroup} }

// TimeGroup groups by the bucket of a time column. A bucket is half-open and starts at the
// start of the interval in the time zone, an IANA name.
func TimeGroup(c schema.Col[time.Time], interval query.Interval, timezone string) Group {
	return Group{col: c, kind: timeGroup, interval: interval, timezone: timezone}
}

type measureKind int

const (
	timeMeasure measureKind = iota
	boolMeasure
)

// Measure is one value field of an aggregate: a column of the Spec table. Build it with
// TimeMeasure or BoolMeasure.
type Measure struct {
	col  schema.AnyCol
	kind measureKind
}

// TimeMeasure measures a time column: the number of rows with a value, the minimum and the maximum.
func TimeMeasure(c schema.Col[time.Time]) Measure { return Measure{col: c, kind: timeMeasure} }

// BoolMeasure measures a boolean column: the number of rows with a value, of true and of false.
func BoolMeasure(c schema.Col[bool]) Measure { return Measure{col: c, kind: boolMeasure} }

// AggregateQuery is one aggregate. Groups and Measures are listed in request order, which
// Order and the result refer to by index. With no group the answer has the total only. Limit
// is the number of groups, with DefaultLimit for none.
type AggregateQuery struct {
	Where    Cond
	Groups   []Group
	Measures []Measure
	Order    []query.AggregateOrder // nil is the keys ascending, NULL last
	Limit    *int
}

// WithMaxGroupBy sets the number of group fields an aggregate takes. The default is
// DefaultMaxGroupBy.
func WithMaxGroupBy(n int) SpecOption { return func(s *Spec) { s.maxGroupBy = n } }

// intervalUnit is the date_trunc unit of an interval.
func intervalUnit(i query.Interval) (string, bool) {
	switch i {
	case query.Hour:
		return "hour", true
	case query.Day:
		return "day", true
	case query.Week:
		return "week", true
	case query.Month:
		return "month", true
	}
	return "", false
}

// Aggregate computes the values of the rows that match the condition, in total and for each
// group, in one statement: one GROUPING SETS query reads the total and the groups, so
// the total counts the rows the search of the same condition counts. A Limit cuts the groups
// and not the total.
func (s *Spec) Aggregate(ctx context.Context, db DB, q AggregateQuery) (query.AggregateResult, error) {
	st, err := s.buildAggregate(q)
	if err != nil {
		return query.AggregateResult{}, err
	}
	rows, err := db.Query(ctx, st.sql, st.args...)
	if err != nil {
		return query.AggregateResult{}, s.translate(err)
	}
	defer rows.Close()
	var res query.AggregateResult
	for rows.Next() {
		row, err := scanAggregate(rows, q)
		if err != nil {
			return query.AggregateResult{}, s.translate(err)
		}
		if row.grouping == st.mask {
			res.Total = row.values
			continue
		}
		res.Groups = append(res.Groups, query.AggregateGroup{Keys: row.keys, Values: row.values})
	}
	if err := rows.Err(); err != nil {
		return query.AggregateResult{}, s.translate(err)
	}
	return res, nil
}

type aggregateStatement struct {
	sql  string
	args []any
	mask int
}

func (s *Spec) buildAggregate(q AggregateQuery) (aggregateStatement, error) {
	var st aggregateStatement
	maxGroupBy := s.maxGroupBy
	if maxGroupBy == 0 {
		maxGroupBy = DefaultMaxGroupBy
	}
	if len(q.Groups) > maxGroupBy {
		return st, s.invalid("groupBy takes at most %d fields, got %d", maxGroupBy, len(q.Groups))
	}
	limit := query.DefaultLimit
	if q.Limit != nil {
		limit = *q.Limit
	}
	if limit < 0 || limit > s.maxLimit {
		return st, s.invalid("limit %d is out of range 0 to %d", limit, s.maxLimit)
	}
	for _, c := range cols(q) {
		if c.Table() != s.table {
			return st, foreignColumn(c.Table(), c.Name(), s.table)
		}
	}
	b := &builder{}
	where, err := s.whereParts(b, q.Where, nil, false)
	if err != nil {
		return st, err
	}
	exprs, err := s.groupExprs(b, q.Groups)
	if err != nil {
		return st, err
	}
	order, err := s.aggregateOrder(q)
	if err != nil {
		return st, err
	}

	var sel, aliases []string
	for i, e := range exprs {
		alias := "k" + strconv.Itoa(i)
		sel = append(sel, e+" AS "+alias)
		aliases = append(aliases, alias)
	}
	sel = append(sel, "count(*) AS n")
	aliases = append(aliases, "n")
	for j, m := range q.Measures {
		for _, item := range measureSQL(j, m) {
			sel = append(sel, item.sql+" AS "+item.alias)
			aliases = append(aliases, item.alias)
		}
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	from := " FROM " + tableIdent(s.table) + whereSQL
	if len(exprs) == 0 {
		st.sql = "SELECT " + strings.Join(sel, ", ") + ", 0 AS g" + from
		st.args = b.args
		return st, nil
	}
	st.mask = 1<<len(exprs) - 1
	sel = append(sel, "GROUPING("+strings.Join(exprs, ", ")+") AS g")
	aliases = append(aliases, "g")
	list := strings.Join(aliases, ", ")
	st.sql = "WITH a AS (SELECT " + strings.Join(sel, ", ") + from +
		" GROUP BY GROUPING SETS ((" + strings.Join(exprs, ", ") + "), ())) " +
		"SELECT " + list + " FROM ((SELECT " + list + " FROM a WHERE g = " + strconv.Itoa(st.mask) + ") UNION ALL " +
		"(SELECT " + list + " FROM a WHERE g = 0 ORDER BY " + order + " LIMIT " + b.arg(limit) + ")) u " +
		"ORDER BY g DESC, " + order
	st.args = b.args
	return st, nil
}

func cols(q AggregateQuery) []schema.AnyCol {
	var out []schema.AnyCol
	for _, g := range q.Groups {
		out = append(out, g.col)
	}
	for _, m := range q.Measures {
		out = append(out, m.col)
	}
	return out
}

// groupExprs returns the SQL of each group field. A time group's expression repeats the
// same text, and so the same bind argument, wherever it appears, so the database matches it.
func (s *Spec) groupExprs(b *builder, groups []Group) ([]string, error) {
	exprs := make([]string, len(groups))
	seen := map[string]bool{}
	for i, g := range groups {
		col := ident(g.col.Table(), g.col.Name())
		if seen[col] {
			return nil, s.invalid("group field %s is given twice", g.col.Name())
		}
		seen[col] = true
		if g.kind == textGroup {
			exprs[i] = col
			continue
		}
		unit, ok := intervalUnit(g.interval)
		if !ok {
			return nil, s.invalid("unknown interval %d", g.interval)
		}
		// The database knows the zone names: an unknown one fails the statement with an invalid
		// parameter error, which TranslateSearchError answers as invalid input. "Local" is the
		// name of the Go process zone and the database does not know it.
		if g.timezone == "" || strings.EqualFold(g.timezone, "Local") {
			return nil, s.invalid("unknown time zone %q: give an IANA name such as UTC", g.timezone)
		}
		exprs[i] = fmt.Sprintf("date_trunc('%s', %s, %s::text)", unit, col, b.arg(g.timezone))
	}
	return exprs, nil
}

func measureSQL(j int, m Measure) []measureItem {
	col := ident(m.col.Table(), m.col.Name())
	p := "m" + strconv.Itoa(j)
	if m.kind == timeMeasure {
		return []measureItem{{"count(" + col + ")", p + "n"}, {"min(" + col + ")", p + "a"}, {"max(" + col + ")", p + "b"}}
	}
	return []measureItem{{"count(" + col + ")", p + "n"}, {"count(*) FILTER (WHERE " + col + ")", p + "t"}, {"count(*) FILTER (WHERE NOT " + col + ")", p + "f"}}
}

// measureItem is one select item of a measure and its alias.
type measureItem struct{ sql, alias string }

// aggregateOrder returns the ORDER BY list of the groups: the requested keys, then every
// group key ascending, so the order is total.
func (s *Spec) aggregateOrder(q AggregateQuery) (string, error) {
	if q.Order != nil && len(q.Order) == 0 {
		return "", s.invalid("order must not be empty")
	}
	var parts []string
	seen := map[string]bool{}
	for _, o := range q.Order {
		name, err := s.orderAlias(q, o)
		if err != nil {
			return "", err
		}
		if seen[name] {
			return "", s.invalid("order key %s is given twice", name)
		}
		seen[name] = true
		parts = append(parts, name+" "+sqlDirection(o.Direction)+" NULLS LAST")
	}
	for i := range q.Groups {
		if name := "k" + strconv.Itoa(i); !seen[name] {
			parts = append(parts, name+" ASC NULLS LAST")
		}
	}
	if len(parts) == 0 {
		return "n DESC", nil
	}
	return strings.Join(parts, ", "), nil
}

func (s *Spec) orderAlias(q AggregateQuery, o query.AggregateOrder) (string, error) {
	if o.Direction != query.Asc && o.Direction != query.Desc {
		return "", s.invalid("unknown order direction %d", o.Direction)
	}
	idx := strconv.Itoa(o.Index)
	switch o.By {
	case query.ByCount:
		return "n", nil
	case query.ByKey:
		if o.Index < 0 || o.Index >= len(q.Groups) {
			return "", s.invalid("order by key %d: the request has %d group fields", o.Index, len(q.Groups))
		}
		return "k" + idx, nil
	case query.ByValueCount, query.ByMin, query.ByMax, query.ByTrueCount, query.ByFalseCount:
		return s.measureAlias(q, o)
	}
	return "", s.invalid("unknown order part %d", o.By)
}

// measureAlias is the column of a measure part of an order.
func (s *Spec) measureAlias(q AggregateQuery, o query.AggregateOrder) (string, error) {
	idx := strconv.Itoa(o.Index)
	if o.Index < 0 || o.Index >= len(q.Measures) {
		return "", s.invalid("order by value %d: the request has %d value fields", o.Index, len(q.Measures))
	}
	kind := q.Measures[o.Index].kind
	switch {
	case o.By == query.ByValueCount:
		return "m" + idx + "n", nil
	case o.By == query.ByMin && kind == timeMeasure:
		return "m" + idx + "a", nil
	case o.By == query.ByMax && kind == timeMeasure:
		return "m" + idx + "b", nil
	case o.By == query.ByTrueCount && kind == boolMeasure:
		return "m" + idx + "t", nil
	case o.By == query.ByFalseCount && kind == boolMeasure:
		return "m" + idx + "f", nil
	}
	return "", s.invalid("order part %d does not apply to the value field %d", o.By, o.Index)
}

// aggregateRow is a row of the statement: the values, the group keys and the grouping bits.
type aggregateRow struct {
	values   query.AggregateValues
	keys     []query.GroupKey
	grouping int
}

// scanAggregate reads one row: the keys, the count, the columns of each measure and the
// grouping bits.
func scanAggregate(rows pgx.Rows, q AggregateQuery) (aggregateRow, error) {
	keys := make([]query.GroupKey, len(q.Groups))
	var dest []any
	for i, g := range q.Groups {
		if g.kind == textGroup {
			dest = append(dest, &keys[i].Text)
		} else {
			dest = append(dest, &keys[i].Time)
		}
	}
	var vals query.AggregateValues
	dest = append(dest, &vals.Count)
	times := make([]query.TimeValue, 0, len(q.Measures))
	bools := make([]query.BoolValue, 0, len(q.Measures))
	for _, m := range q.Measures {
		if m.kind == timeMeasure {
			times = append(times, query.TimeValue{})
		} else {
			bools = append(bools, query.BoolValue{})
		}
	}
	ti, bi := 0, 0
	for _, m := range q.Measures {
		if m.kind == timeMeasure {
			v := &times[ti]
			dest = append(dest, &v.Count, &v.Min, &v.Max)
			ti++
		} else {
			v := &bools[bi]
			dest = append(dest, &v.Count, &v.TrueCount, &v.FalseCount)
			bi++
		}
	}
	var g int
	dest = append(dest, &g)
	if err := rows.Scan(dest...); err != nil {
		return aggregateRow{}, err
	}
	vals.Times, vals.Bools = times, bools
	return aggregateRow{values: vals, keys: keys, grouping: g}, nil
}
