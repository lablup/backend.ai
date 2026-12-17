package search

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// DefaultMaxGroupBy is the number of group fields of a Spec that sets no MaxGroupBy.
const DefaultMaxGroupBy = 2

type groupKind int

const (
	textGroup groupKind = iota
	timeGroup
	uuidGroup
	boolGroup
)

// Group is one group field of an aggregate: a column of the Spec table, or with ToManyGroup a
// column of a child table. Build it with TextGroup, UUIDGroup, IDGroup, TimeGroup or
// ToManyGroup.
type Group struct {
	col      schema.AnyCol
	kind     groupKind
	interval query.Interval
	timezone string
	skipNull bool
	join     schema.AnyCol // ToManyGroup: the column of the child table that equals the row id
	nested   bool          // ToManyGroup of a ToManyGroup
}

// TextGroup groups by the value of a string or an enum column. A NULL value is the group with
// a null key.
func TextGroup[T ~string](c schema.Col[T]) Group { return Group{col: c, kind: textGroup} }

// UUIDGroup groups by the value of a uuid column. A NULL value is the group with a null key.
func UUIDGroup(c schema.Col[uuid.UUID]) Group { return Group{col: c, kind: uuidGroup} }

// BoolGroup groups by the value of a boolean column: the groups are false and true, and a NULL
// value is the group with a null key. An order by the key puts false before true.
func BoolGroup(c schema.Col[bool]) Group { return Group{col: c, kind: boolGroup} }

// IDGroup is UUIDGroup for a column of a typed id.
func IDGroup[T TypedID](c schema.Col[T]) Group { return Group{col: c, kind: uuidGroup} }

// WithoutNull leaves the group with a null key out of the groups. The total still counts the
// rows with no value.
func (g Group) WithoutNull() Group {
	g.skipNull = true
	return g
}

// ToManyGroup groups the rows by a column of their child rows: a row is in the group of each
// distinct value of its children and counts once in each, and once in the total. join is the
// column of the child table that equals the row id, as in Exists, and child is a group of a
// column of the child table. A row with no child is in the group with a null key. The Spec
// needs one id or key column.
func ToManyGroup(join schema.AnyCol, child Group) Group {
	child.nested = child.join != nil
	child.join = join
	return child
}

// TimeGroup groups by the bucket of a time column. A bucket is half-open and starts at the
// start of the interval in the time zone, an IANA name.
func TimeGroup(c schema.Col[time.Time], interval query.Interval, timezone string) Group {
	return Group{col: c, kind: timeGroup, interval: interval, timezone: timezone}
}

type measureKind int

const (
	timeMeasure measureKind = iota
	boolMeasure
	decimalMeasure
)

// Measure is one value field of an aggregate: a column of the Spec table. Build it with
// TimeMeasure, BoolMeasure or DecimalMeasure.
type Measure struct {
	col  schema.AnyCol
	kind measureKind
}

// TimeMeasure measures a time column: the number of rows with a value, the minimum and the maximum.
func TimeMeasure(c schema.Col[time.Time]) Measure { return Measure{col: c, kind: timeMeasure} }

// BoolMeasure measures a boolean column: the number of rows with a value, of true and of false.
func BoolMeasure(c schema.Col[bool]) Measure { return Measure{col: c, kind: boolMeasure} }

// DecimalMeasure measures an integer or a numeric column: the number of rows with a value, the
// sum, the minimum and the maximum. The sum, minimum and maximum are nil when no row has a value.
func DecimalMeasure[T int16 | int32 | int64 | pgtype.Numeric](c schema.Col[T]) Measure {
	return Measure{col: c, kind: decimalMeasure}
}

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
// group, in one statement, so the total counts the rows the search of the same condition
// counts. One GROUPING SETS query reads the total and the groups; with a ToManyGroup the groups
// come from a DISTINCT ON subquery with GROUP BY and the total from the table, joined by
// UNION ALL. A Limit cuts the groups
// and not the total.
func (s *Spec) Aggregate(ctx context.Context, db DB, q AggregateQuery) (query.AggregateResult, error) {
	st, err := s.buildAggregate(q)
	if err != nil {
		return query.AggregateResult{}, err
	}
	checktx.Reached(ctx)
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
	if err := s.checkAggregateColumns(q); err != nil {
		return st, err
	}
	b := &builder{}
	where, err := s.whereParts(b, q.Where, nil, false)
	if err != nil {
		return st, err
	}
	gs, err := s.groupExprs(b, q.Groups)
	if err != nil {
		return st, err
	}
	exprs := gs.exprs
	order, err := s.aggregateOrder(q)
	if err != nil {
		return st, err
	}

	items := selectItems{measures: q.Measures}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	table := tableIdent(s.table)
	if len(exprs) == 0 {
		sel, _ := items.of(nil)
		st.sql = "SELECT " + strings.Join(sel, ", ") + ", 0 AS g FROM " + table + whereSQL
		st.args = b.args
		return st, nil
	}
	st.mask = 1<<len(exprs) - 1
	var cte string
	var aliases []string
	if gs.joins == nil {
		sel, al := items.of(exprs)
		aliases = al
		sel = append(sel, "GROUPING("+strings.Join(exprs, ", ")+") AS g")
		cte = "SELECT " + strings.Join(sel, ", ") + " FROM " + table + whereSQL +
			" GROUP BY GROUPING SETS ((" + strings.Join(exprs, ", ") + "), ())"
	} else {
		cte, aliases = s.toManyStatement(gs, aggregateParts{items: items, where: whereSQL, mask: st.mask, cols: s.readColumns(q)})
	}
	aliases = append(aliases, "g")
	list := strings.Join(aliases, ", ")
	var notNull string
	for i, g := range q.Groups {
		if g.skipNull {
			notNull += " AND k" + strconv.Itoa(i) + " IS NOT NULL"
		}
	}
	st.sql = "WITH a AS (" + cte + ") " +
		"SELECT " + list + " FROM ((SELECT " + list + " FROM a WHERE g = " + strconv.Itoa(st.mask) + ") UNION ALL " +
		"(SELECT " + list + " FROM a WHERE g = 0" + notNull + " ORDER BY " + order + " LIMIT " + b.arg(limit) + ")) u " +
		"ORDER BY g DESC, " + order
	st.args = b.args
	return st, nil
}

// toManyStatement returns the CTE of an aggregate with a ToManyGroup and the aliases of its
// columns. The groups are read from one row for each distinct (row, key of a to-many group)
// pair, so a row counts once in each of its groups; the total is read from the table itself,
// so it counts each row once.
func (s *Spec) toManyStatement(gs groupSQL, p aggregateParts) (string, []string) {
	exprs, joined, whereSQL, mask, items := gs.exprs, gs.joins, p.where, p.mask, p.items
	table := tableIdent(s.table)
	keys := make([]string, len(exprs))
	var inner, distinct, joins []string
	for i, e := range exprs {
		if j, ok := joined[i]; ok {
			alias := "_tm" + strconv.Itoa(i)
			inner = append(inner, e+" AS "+pgx.Identifier{alias}.Sanitize())
			distinct = append(distinct, e)
			if j != "" {
				joins = append(joins, j)
			}
			keys[i] = ident(s.table, schema.Column(alias))
			continue
		}
		keys[i] = e
	}
	rootKey := ident(s.table, s.rootKey())
	src := "(SELECT DISTINCT ON (" + rootKey + ", " + strings.Join(distinct, ", ") + ") " + strings.Join(p.cols, ", ") + ", " +
		strings.Join(inner, ", ") + " FROM " + table + strings.Join(joins, "") + whereSQL + ") AS " + table
	sel, aliases := items.of(keys)
	groups := "SELECT " + strings.Join(sel, ", ") + ", 0 AS g FROM " + src + " GROUP BY " + strings.Join(keys, ", ")
	nulls := make([]string, len(exprs))
	for i := range nulls {
		nulls[i] = "NULL"
	}
	tsel, _ := items.of(nulls)
	total := "SELECT " + strings.Join(tsel, ", ") + ", " + strconv.Itoa(mask) + " AS g FROM " + table + whereSQL
	return groups + " UNION ALL " + total, aliases
}

// appendColumn appends the identifier of c to cols when cols does not hold it.
func appendColumn(cols []string, c schema.AnyCol) []string {
	if id := ident(c.Table(), c.Name()); !slices.Contains(cols, id) {
		cols = append(cols, id)
	}
	return cols
}

// readColumns returns the columns of the Spec table a to-many statement selects: the row key,
// the measure columns and the columns of the groups that are not to-many.
func (s *Spec) readColumns(q AggregateQuery) []string {
	cols := []string{ident(s.table, s.rootKey())}
	for _, g := range q.Groups {
		if g.join == nil {
			cols = appendColumn(cols, g.col)
		}
	}
	for _, m := range q.Measures {
		cols = appendColumn(cols, m.col)
	}
	return cols
}

// checkAggregateColumns checks that each column is of the table the query reads: a group column of the
// Spec table, a ToManyGroup column of the table of its join, a measure column of the Spec table.
func (s *Spec) checkAggregateColumns(q AggregateQuery) error {
	for _, g := range q.Groups {
		if g.join == nil {
			if g.col.Table() != s.table {
				return foreignColumn(g.col.Table(), g.col.Name(), s.table)
			}
			continue
		}
		if g.nested {
			return s.invalid("ToManyGroup of a ToManyGroup is not supported")
		}
		if g.join.Table() == s.table {
			return s.invalid("the join column of a ToManyGroup is of the table of the Spec: give a column of the child table")
		}
		if g.col.Table() != g.join.Table() {
			return foreignColumn(g.col.Table(), g.col.Name(), g.join.Table())
		}
		if s.rootKey() == "" {
			return s.invalid("ToManyGroup needs a Spec with one id or key column")
		}
	}
	for _, m := range q.Measures {
		if m.col.Table() != s.table {
			return foreignColumn(m.col.Table(), m.col.Name(), s.table)
		}
	}
	return nil
}

// groupSQL is the SQL of the group fields: each field's expression and, by the index of a
// ToManyGroup, its child join. joins is nil when no group is to-many.
type groupSQL struct {
	exprs []string
	joins map[int]string
}

// selectItems lists the select items of a branch of an aggregate.
type selectItems struct{ measures []Measure }

// of returns the select items and their aliases: the keys by their SQL, the count and the
// measures. keys is the SQL of each group key.
func (si selectItems) of(keys []string) (sel, aliases []string) {
	for i, e := range keys {
		alias := "k" + strconv.Itoa(i)
		sel = append(sel, e+" AS "+alias)
		aliases = append(aliases, alias)
	}
	sel = append(sel, "count(*) AS n")
	aliases = append(aliases, "n")
	for j, m := range si.measures {
		for _, item := range measureSQL(j, m) {
			sel = append(sel, item.sql+" AS "+item.alias)
			aliases = append(aliases, item.alias)
		}
	}
	return sel, aliases
}

// aggregateParts are the pieces of the statement a to-many CTE reuses: the select items of a
// branch, the WHERE clause and the grouping bits of the total.
type aggregateParts struct {
	items selectItems
	where string
	mask  int
	cols  []string // the columns of the table the groups and the measures read
}

// groupExprs returns the SQL of each group field. A time group's expression repeats the
// same text, and so the same bind argument, wherever it appears, so the database matches it.
// A ToManyGroup reads a column of a child join, "_c<i>" of the first group that names the
// join column: the groups of one join column share one join, so their values come from the
// same child row. joined holds the join clause by the index of the group, empty for a group
// that shares the join of an earlier one.
func (s *Spec) groupExprs(b *builder, groups []Group) (groupSQL, error) {
	exprs := make([]string, len(groups))
	var joined map[int]string
	seen := map[string]bool{}
	aliases := map[string]schema.Table{}
	for i, g := range groups {
		col := ident(g.col.Table(), g.col.Name())
		name := col
		if g.join != nil {
			if joined == nil {
				joined = map[int]string{}
			}
			key := ident(g.join.Table(), g.join.Name())
			alias, shared := aliases[key]
			if !shared {
				alias = schema.Table("_c" + strconv.Itoa(i))
				aliases[key] = alias
				joined[i] = " LEFT JOIN " + tableIdent(g.join.Table()) + " AS " + tableIdent(alias) +
					" ON " + ident(alias, g.join.Name()) + " = " + ident(s.table, s.rootKey())
			} else {
				joined[i] = ""
			}
			col = ident(alias, g.col.Name())
		}
		if seen[name] {
			return groupSQL{}, s.invalid("group field %s is given twice", g.col.Name())
		}
		seen[name] = true
		if g.kind != timeGroup {
			exprs[i] = col
			continue
		}
		unit, ok := intervalUnit(g.interval)
		if !ok {
			return groupSQL{}, s.invalid("unknown interval %d", g.interval)
		}
		// The database knows the zone names: an unknown one fails the statement with an invalid
		// parameter error, which TranslateSearchError answers as invalid input. "Local" is the
		// name of the Go process zone and the database does not know it.
		if g.timezone == "" || strings.EqualFold(g.timezone, "Local") {
			return groupSQL{}, s.invalid("unknown time zone %q: give an IANA name such as UTC", g.timezone)
		}
		exprs[i] = fmt.Sprintf("date_trunc('%s', %s, %s::text)", unit, col, b.arg(g.timezone))
	}
	return groupSQL{exprs: exprs, joins: joined}, nil
}

func measureSQL(j int, m Measure) []measureItem {
	col := ident(m.col.Table(), m.col.Name())
	p := "m" + strconv.Itoa(j)
	switch m.kind {
	case timeMeasure:
		return []measureItem{{"count(" + col + ")", p + "n"}, {"min(" + col + ")", p + "a"}, {"max(" + col + ")", p + "b"}}
	case decimalMeasure:
		return []measureItem{{"count(" + col + ")", p + "n"}, {"sum(" + col + ")::numeric", p + "s"},
			{"min(" + col + ")::numeric", p + "a"}, {"max(" + col + ")::numeric", p + "b"}}
	case boolMeasure:
		return []measureItem{{"count(" + col + ")", p + "n"}, {"count(*) FILTER (WHERE " + col + ")", p + "t"}, {"count(*) FILTER (WHERE NOT " + col + ")", p + "f"}}
	}
	return nil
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
	case query.ByValueCount, query.ByMin, query.ByMax, query.BySum, query.ByTrueCount, query.ByFalseCount:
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
	case o.By == query.ByMin && (kind == timeMeasure || kind == decimalMeasure):
		return "m" + idx + "a", nil
	case o.By == query.ByMax && (kind == timeMeasure || kind == decimalMeasure):
		return "m" + idx + "b", nil
	case o.By == query.BySum && kind == decimalMeasure:
		return "m" + idx + "s", nil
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
		switch g.kind {
		case textGroup:
			dest = append(dest, &keys[i].Text)
		case uuidGroup:
			dest = append(dest, &keys[i].UUID)
		case timeGroup:
			dest = append(dest, &keys[i].Time)
		case boolGroup:
			dest = append(dest, &keys[i].Bool)
		}
	}
	var vals query.AggregateValues
	dest = append(dest, &vals.Count)
	var nTime, nBool, nDecimal int
	for _, m := range q.Measures {
		switch m.kind {
		case timeMeasure:
			nTime++
		case boolMeasure:
			nBool++
		case decimalMeasure:
			nDecimal++
		}
	}
	times := make([]query.TimeValue, nTime)
	bools := make([]query.BoolValue, nBool)
	decimals := make([]query.DecimalValue, nDecimal)
	nums := make([][3]pgtype.Numeric, nDecimal)
	ti, bi, di := 0, 0, 0
	for _, m := range q.Measures {
		switch m.kind {
		case timeMeasure:
			v := &times[ti]
			dest = append(dest, &v.Count, &v.Min, &v.Max)
			ti++
		case boolMeasure:
			v := &bools[bi]
			dest = append(dest, &v.Count, &v.TrueCount, &v.FalseCount)
			bi++
		case decimalMeasure:
			dest = append(dest, &decimals[di].Count, &nums[di][0], &nums[di][1], &nums[di][2])
			di++
		}
	}
	var g int
	dest = append(dest, &g)
	if err := rows.Scan(dest...); err != nil {
		return aggregateRow{}, err
	}
	for i := range decimals {
		for j, dst := range []**query.Decimal{&decimals[i].Sum, &decimals[i].Min, &decimals[i].Max} {
			d, err := decimalOf(nums[i][j])
			if err != nil {
				return aggregateRow{}, err
			}
			*dst = d
		}
	}
	vals.Times, vals.Bools, vals.Decimals = times, bools, decimals
	return aggregateRow{values: vals, keys: keys, grouping: g}, nil
}

// decimalOf is the text of a numeric value, nil for NULL.
func decimalOf(n pgtype.Numeric) (*query.Decimal, error) {
	if !n.Valid {
		return nil, nil
	}
	v, err := n.Value()
	if err != nil {
		return nil, err
	}
	d := query.Decimal(fmt.Sprint(v))
	return &d, nil
}
