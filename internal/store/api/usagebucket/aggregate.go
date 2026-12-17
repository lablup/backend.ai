package usagebucketstore

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalAggregate counts the buckets that match the filter and sums the usage of their slots,
// in total and for each group. The gate is the global READ of the buckets. The measure is
// over the slot rows: the count of a group is the number of its buckets, and the usage is the
// count, sum, minimum and maximum of the usage of the slots of those buckets. A bucket with no
// slot is in the group with a null slot name. One statement reads the total and the groups.
//
// The frame of the search (search.Spec.Aggregate) measures a column of the table it reads, and
// the usage is a column of the slot table, so the statement is built here.
func (s *Store) GlobalAggregate(ctx context.Context, in usagebucket.AggregateInput) (query.AggregateResult, error) {
	if err := in.Validate(s.kind); err != nil {
		return query.AggregateResult{}, err
	}
	return pipeline.Read(ctx, s.env, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in usagebucket.AggregateInput
}

func (r aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: usagebucket.AggregateOperation(r.s.kind)}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	st, err := r.s.aggregateStatement(r.in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	checktx.Reached(ctx)
	rows, err := tx.Query(ctx, st.sql, st.args)
	if err != nil {
		return query.AggregateResult{}, db.TranslateSearchError(err, r.s.kind.Type())
	}
	defer rows.Close()
	var res query.AggregateResult
	for rows.Next() {
		row, err := scanAggregateRow(rows, r.in.GroupBy)
		if err != nil {
			return query.AggregateResult{}, db.TranslateSearchError(err, r.s.kind.Type())
		}
		if row.grouping == st.mask {
			res.Total = row.values
			continue
		}
		res.Groups = append(res.Groups, query.AggregateGroup{Keys: row.keys, Values: row.values})
	}
	if err := rows.Err(); err != nil {
		return query.AggregateResult{}, db.TranslateSearchError(err, r.s.kind.Type())
	}
	return res, nil
}

type statement struct {
	sql  string
	args pgx.NamedArgs
	// mask is the value of GROUPING for the total row.
	mask int
}

// args collects the named bind arguments of a statement.
type args struct{ named pgx.NamedArgs }

// bind adds v as an argument and returns its placeholder.
func bind[T any](a *args, v T) string {
	name := "p" + strconv.Itoa(len(a.named))
	a.named[name] = v
	return "@" + name
}

// aggregateStatement builds the statement of an aggregate: the keys and the usage are computed
// in a subquery, so a time key is written once, and a GROUPING SETS query reads the total and
// the groups from it. The groups are ordered and cut by the limit as the frame does.
func (s *Store) aggregateStatement(in usagebucket.AggregateInput) (statement, error) {
	var st statement
	a := &args{named: pgx.NamedArgs{}}
	limit := query.DefaultLimit
	if in.Limit != nil {
		limit = *in.Limit
	}
	keys := make([]string, len(in.GroupBy))
	for i, g := range in.GroupBy {
		k, err := s.keyExpr(a, g)
		if err != nil {
			return st, err
		}
		keys[i] = k + " AS k" + strconv.Itoa(i)
	}
	where, err := s.filterSQL(a, in.Filter)
	if err != nil {
		return st, err
	}
	b, sl, t := ident(s.cols.table), ident(s.cols.slots), ident(schema.ResourceSlotTypes)
	inner := "SELECT " + strings.Join(append([]string{"b." + col(s.cols.id) + " AS bid"}, append(keys, "s."+col(s.cols.slotsUsage)+" AS u")...), ", ") +
		" FROM " + b + " b LEFT JOIN " + sl + " s ON s." + col(s.cols.slotsBucket) + " = b." + col(s.cols.id) +
		" LEFT JOIN " + t + " t ON t." + col(schema.ResourceSlotTypesID) + " = s." + col(s.cols.slotsType)
	if where != "" {
		inner += " WHERE " + where
	}
	names := make([]string, len(in.GroupBy))
	for i := range names {
		names[i] = "k" + strconv.Itoa(i)
	}
	measures := "count(DISTINCT bid) AS n, count(u) AS mn, sum(u) AS ms, min(u) AS ma, max(u) AS mb"
	cols := s.resultColumns(in.GroupBy)
	if len(names) == 0 {
		st.sql = "WITH a AS (SELECT " + measures + ", 0 AS g FROM (" + inner + ") x) SELECT " + cols + " FROM a"
		st.args = a.named
		return st, nil
	}
	if limit < 0 || limit > usagebucket.MaxLimit {
		return st, s.invalid("limit is out of range 0 to 100")
	}
	order, err := s.aggregateOrder(in)
	if err != nil {
		return st, err
	}
	st.mask = 1<<len(names) - 1
	var notNull string
	for i, g := range in.GroupBy {
		if g.WithoutNull {
			notNull += " AND k" + strconv.Itoa(i) + " IS NOT NULL"
		}
	}
	list := strings.Join(append(append([]string{}, names...), "n", "mn", "ms", "ma", "mb", "g"), ", ")
	st.sql = "WITH a AS (SELECT " + strings.Join(names, ", ") + ", " + measures + ", GROUPING(" + strings.Join(names, ", ") + ") AS g" +
		" FROM (" + inner + ") x GROUP BY GROUPING SETS ((" + strings.Join(names, ", ") + "), ())), " +
		"u AS ((SELECT " + list + " FROM a WHERE g = " + strconv.Itoa(st.mask) + ") UNION ALL " +
		"(SELECT " + list + " FROM a WHERE g = 0" + notNull + " ORDER BY " + order + " LIMIT " + bind(a, limit) + ")) " +
		"SELECT " + cols + " FROM u ORDER BY g DESC, " + order
	st.args = a.named
	return st, nil
}

// keyExpr is the SQL of a group key over the aliases of the subquery.
func (s *Store) keyExpr(a *args, g usagebucket.Group) (string, error) {
	switch g.Field {
	case usagebucket.GroupSlotName:
		return "t." + col(schema.ResourceSlotTypesSlotName), nil
	case usagebucket.GroupTarget:
		return "b." + col(s.cols.target), nil
	case usagebucket.GroupPeriodStart:
		unit, ok := intervalUnit(g.Interval)
		if !ok {
			return "", s.invalid(fmt.Sprintf("unknown interval %d", g.Interval))
		}
		if g.Timezone == "" || strings.EqualFold(g.Timezone, "Local") {
			return "", s.invalid(fmt.Sprintf("unknown time zone %q: give an IANA name such as UTC", g.Timezone))
		}
		return "date_trunc('" + unit + "', b." + col(s.cols.start) + "::timestamp) AT TIME ZONE " + bind(a, g.Timezone) + "::text", nil
	}
	return "", s.invalid("unknown group field")
}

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

// aggregateOrder is the ORDER BY list of the groups: the requested keys, then every group key
// ascending, so the order is total.
func (s *Store) aggregateOrder(in usagebucket.AggregateInput) (string, error) {
	var parts []string
	seen := map[string]bool{}
	for _, o := range in.Order {
		name, err := s.orderAlias(in, o.Field)
		if err != nil {
			return "", err
		}
		if seen[name] {
			return "", s.invalid(fmt.Sprintf("order key %s is given twice", name))
		}
		seen[name] = true
		dir := "ASC"
		if o.Direction == query.Desc {
			dir = "DESC"
		}
		parts = append(parts, name+" "+dir+" NULLS LAST")
	}
	for i := range in.GroupBy {
		if name := "k" + strconv.Itoa(i); !seen[name] {
			parts = append(parts, name+" ASC NULLS LAST")
		}
	}
	return strings.Join(parts, ", "), nil
}

func (s *Store) orderAlias(in usagebucket.AggregateInput, p usagebucket.AggregatePart) (string, error) {
	field := usagebucket.GroupPeriodStart
	switch p {
	case usagebucket.PartCount:
		return "n", nil
	case usagebucket.PartUsageSum:
		return "ms", nil
	case usagebucket.PartUsageMin:
		return "ma", nil
	case usagebucket.PartUsageMax:
		return "mb", nil
	case usagebucket.PartPeriodStart:
	case usagebucket.PartSlotName:
		field = usagebucket.GroupSlotName
	case usagebucket.PartTarget:
		field = usagebucket.GroupTarget
	default:
		return "", s.invalid(fmt.Sprintf("unknown order part %d", p))
	}
	for i, g := range in.GroupBy {
		if g.Field == field {
			return "k" + strconv.Itoa(i), nil
		}
	}
	return "", s.invalid("an order by a group key needs the field in groupBy")
}

func (s *Store) invalid(msg string) error {
	return errcode.NewEntity(s.kind.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

type aggregateRow struct {
	keys     []query.GroupKey
	values   query.AggregateValues
	grouping int
}

// maxKeys is the number of key columns every row has: the groups, then null text.
const maxKeys = usagebucket.MaxGroupBy

// scanKeys is the number of key columns scanAggregateRow reads. These two constants do not
// compile when it differs from maxKeys.
const (
	scanKeys      = 2
	_        uint = maxKeys - scanKeys
	_        uint = scanKeys - maxKeys
)

// resultColumns is the select list of the result: maxKeys key columns as text, then the
// measures and the grouping. A time key is written as an RFC 3339 text in UTC.
func (s *Store) resultColumns(groups []usagebucket.Group) string {
	out := make([]string, 0, maxKeys+6)
	for i := range maxKeys {
		switch {
		case i >= len(groups):
			out = append(out, "NULL::text AS o"+strconv.Itoa(i))
		case groups[i].Field == usagebucket.GroupPeriodStart:
			out = append(out, "to_char(k"+strconv.Itoa(i)+" AT TIME ZONE 'UTC', '"+timeKeyFormat+"') AS o"+strconv.Itoa(i))
		default:
			out = append(out, "k"+strconv.Itoa(i)+"::text AS o"+strconv.Itoa(i))
		}
	}
	return strings.Join(append(out, "n", "mn", "ms::text AS ms_t", "ma::text AS ma_t", "mb::text AS mb_t", "g"), ", ")
}

// timeKeyFormat is the to_char format of a time key, the reference time layout of time.RFC3339 in UTC.
const timeKeyFormat = `YYYY-MM-DD"T"HH24:MI:SS"Z"`

// scanAggregateRow reads a row of the select list of resultColumns.
func scanAggregateRow(rows pgx.Rows, groups []usagebucket.Group) (aggregateRow, error) {
	var k [maxKeys]*string
	var n, mn int
	var sum, minimum, maximum *string
	row := aggregateRow{keys: make([]query.GroupKey, len(groups))}
	if err := rows.Scan(&k[0], &k[1], &n, &mn, &sum, &minimum, &maximum, &row.grouping); err != nil {
		return row, err
	}
	for i, g := range groups {
		if k[i] == nil {
			continue
		}
		switch g.Field {
		case usagebucket.GroupPeriodStart:
			t, err := time.Parse(time.RFC3339, *k[i])
			if err != nil {
				return row, err
			}
			row.keys[i].Time = &t
		case usagebucket.GroupSlotName:
			row.keys[i].Text = k[i]
		case usagebucket.GroupTarget:
			id, err := uuid.Parse(*k[i])
			if err != nil {
				return row, err
			}
			row.keys[i].UUID = &id
		}
	}
	row.values = query.AggregateValues{Count: n, Decimals: []query.DecimalValue{{Count: mn, Sum: decimal(sum), Min: decimal(minimum), Max: decimal(maximum)}}}
	return row, nil
}

func decimal(s *string) *query.Decimal {
	if s == nil {
		return nil
	}
	d := query.Decimal(*s)
	return &d
}

// filterSQL writes a filter as a condition on the alias b of the bucket table. The values are
// bind arguments. An operator list that is empty and a filter with no operator are invalid
// input, as in the search.
func (s *Store) filterSQL(a *args, f usagebucket.Filter) (string, error) {
	c := s.cols
	var parts []string
	add := func(sql string, err error) error {
		if err != nil {
			return err
		}
		if sql != "" {
			parts = append(parts, sql)
		}
		return nil
	}
	uuids := []struct {
		f    *query.UUIDFilter
		col  schema.AnyCol
		name string
	}{{f.ID, c.id, "id"}, {f.ResourceGroupID, c.resourceGrp, "resourceGroupId"}, {f.DomainID, c.domain, "domainId"}}
	if c.project != nil {
		uuids = append(uuids, struct {
			f    *query.UUIDFilter
			col  schema.AnyCol
			name string
		}{f.ProjectID, *c.project, "projectId"})
	} else if f.ProjectID != nil {
		return "", s.invalid("the usage bucket has no projectId")
	}
	if c.user != nil {
		uuids = append(uuids, struct {
			f    *query.UUIDFilter
			col  schema.AnyCol
			name string
		}{f.UserID, *c.user, "userId"})
	} else if f.UserID != nil {
		return "", s.invalid("the usage bucket has no userId")
	}
	for _, u := range uuids {
		if err := add(s.uuidSQL(a, "b."+col(u.col), u.f)); err != nil {
			return "", err
		}
	}
	for _, d := range []struct {
		f   *query.TimeFilter
		col schema.AnyCol
	}{{f.PeriodStart, c.start}, {f.PeriodEnd, c.end}} {
		if err := add(s.dateSQL(a, "b."+col(d.col), d.f)); err != nil {
			return "", err
		}
	}
	for _, n := range []struct {
		list []usagebucket.Filter
		join string
		not  bool
	}{{f.And, " AND ", false}, {f.Or, " OR ", false}, {f.Not, " OR ", true}} {
		if n.list == nil {
			continue
		}
		subs := make([]string, 0, len(n.list))
		for _, sub := range n.list {
			sql, err := s.filterSQL(a, sub)
			if err != nil {
				return "", err
			}
			if sql == "" {
				return "", s.invalid("a nested filter has no condition")
			}
			subs = append(subs, "("+sql+")")
		}
		if len(subs) == 0 {
			return "", s.invalid("a nested filter has no condition")
		}
		sql := "(" + strings.Join(subs, n.join) + ")"
		if n.not {
			sql = "NOT " + sql
		}
		parts = append(parts, sql)
	}
	return strings.Join(parts, " AND "), nil
}

func (s *Store) uuidSQL(a *args, column string, f *query.UUIDFilter) (string, error) {
	if f == nil {
		return "", nil
	}
	var parts []string
	if f.Equals != nil {
		parts = append(parts, column+" = "+bind(a, *f.Equals))
	}
	if f.NotEquals != nil {
		parts = append(parts, column+" <> "+bind(a, *f.NotEquals))
	}
	if f.In != nil {
		parts = append(parts, column+" = ANY("+bind(a, f.In)+")")
	}
	if f.NotIn != nil {
		parts = append(parts, "NOT ("+column+" = ANY("+bind(a, f.NotIn)+"))")
	}
	if len(parts) == 0 {
		return "", s.invalid("a uuid filter has no operator")
	}
	return strings.Join(parts, " AND "), nil
}

func (s *Store) dateSQL(a *args, column string, f *query.TimeFilter) (string, error) {
	if f == nil {
		return "", nil
	}
	var parts []string
	if f.Before != nil {
		parts = append(parts, column+" < "+bind(a, *f.Before))
	}
	if f.After != nil {
		parts = append(parts, column+" > "+bind(a, *f.After))
	}
	if f.Equals != nil {
		parts = append(parts, column+" = "+bind(a, *f.Equals))
	}
	if f.NotEquals != nil {
		parts = append(parts, column+" <> "+bind(a, *f.NotEquals))
	}
	if len(parts) == 0 {
		return "", s.invalid("a date filter has no operator")
	}
	return strings.Join(parts, " AND "), nil
}

// ident is the quoted name of a table.
func ident(t schema.Table) string { return pgx.Identifier{string(t)}.Sanitize() }

// col is the quoted name of a column.
func col(c schema.AnyCol) string { return pgx.Identifier{string(c.Name())}.Sanitize() }
