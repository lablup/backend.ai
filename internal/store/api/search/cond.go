package search

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/schema"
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
	condTime
	condIn
	condContains
	condInt
	condNumeric
	condArrayAny
	condArrayAll
	condArrayOverlap
	condReadable
)

// Cond is a condition tree over the columns of the Spec table. The zero value is no
// condition: it matches every row. A column is a schema.Col and a value is of its type T;
// a value is always a bind argument. A column of another table fails the search before
// the query runs (ErrForeignColumn).
type Cond struct {
	kind  condKind
	table schema.Table
	col   schema.Column
	val   any
	str   query.StringFilter
	tm    query.TimeFilter
	num   query.IntFilter
	dec   query.DecimalFilter
	subs  []Cond
	join  schema.Column // Exists: the column of the child table (table) that equals the row id
	typ   entity.Type   // ReadableEntity: the entity type of the column
	msg   string        // set when the request built an invalid condition

	// A chained Exists (Reach) joins the child column to a column of the table before it.
	chain       bool
	parentTable schema.Table
	parent      schema.Column
	id          schema.Column // chained Exists: the id column of the child table, for Exists and Labels inside
}

func invalidCond(msg string) Cond { return Cond{msg: msg} }

// Invalid is a condition the request built wrong: the search that holds it, directly or inside
// And, Or, Not and Exists, answers errcode.InvalidInput with msg before it runs.
func Invalid(msg string) Cond { return invalidCond(msg) }

// Eq matches the rows whose column equals v. The type of v is the value type of the
// column: a DomainID for a column of Col[entity.DomainID]. A nil v, a nil pointer
// included, is an invalid condition: use IsNull. A column of a slice type (json, an array,
// bytea) is not comparable, so Eq does not compile for it.
func Eq[T comparable](c schema.Col[T], v T) Cond {
	if rv := reflect.ValueOf(v); any(v) == nil || (rv.Kind() == reflect.Pointer && rv.IsNil()) {
		return invalidCond("Eq of a nil value; use IsNull")
	}
	return Cond{kind: condEq, table: c.Table(), col: c.Name(), val: v}
}

// TypedID is the type of an id column: a comparable id that gives its uuid.
type TypedID interface {
	comparable
	UUID() uuid.UUID
}

// In matches the rows whose id column equals one of vs. An empty list matches no row.
func In[T TypedID](c schema.Col[T], vs []T) Cond {
	ids := make([]uuid.UUID, len(vs))
	for i, v := range vs {
		ids[i] = v.UUID()
	}
	return Cond{kind: condIn, table: c.Table(), col: c.Name(), val: ids}
}

// IsNull matches the rows whose column is NULL.
func IsNull[T any](c schema.Col[T]) Cond {
	return Cond{kind: condIsNull, table: c.Table(), col: c.Name()}
}

// Match matches a string column (text, varchar) with every operator set in f. An empty
// filter is an invalid condition. An enum column does not take it: the list operators and the
// case-insensitive ones need text, so a filter on an enum column is an EnumFilter of
// equality conditions. The i operators scan the table unless the column has a `lower(column)`
// index; a list operator reads an index on the column.
func Match[T ~string](c schema.Col[T], f query.StringFilter) Cond {
	if f.IsEmpty() {
		return invalidCond("Match with an empty filter")
	}
	return Cond{kind: condMatch, table: c.Table(), col: c.Name(), str: f}
}

// MatchNullable is Match for a column that may be NULL: a not operator matches the NULL rows
// too. Each not operator is the NotOrNull of its positive twin (`notEquals` of `equals`, `notIn`
// of `in`), and the other operators apply as in Match.
func MatchNullable[T ~string](c schema.Col[T], f query.StringFilter) Cond {
	if f.IsEmpty() {
		return invalidCond("MatchNullable with an empty filter")
	}
	pos, twins := splitNot(f)
	var cs []Cond
	if !pos.IsEmpty() {
		cs = append(cs, Match(c, pos))
	}
	for _, twin := range twins {
		cs = append(cs, NotOrNull(c, Match(c, twin)))
	}
	return And(cs...)
}

// splitNot splits f into its positive operators and the positive twin of each not operator set.
func splitNot(f query.StringFilter) (query.StringFilter, []query.StringFilter) {
	pos := f
	var twins []query.StringFilter
	negate := func(twin query.StringFilter) { twins = append(twins, twin) }
	if f.NotEquals != nil {
		negate(query.StringFilter{Equals: f.NotEquals})
		pos.NotEquals = nil
	}
	if f.NotContains != nil {
		negate(query.StringFilter{Contains: f.NotContains})
		pos.NotContains = nil
	}
	if f.NotStartsWith != nil {
		negate(query.StringFilter{StartsWith: f.NotStartsWith})
		pos.NotStartsWith = nil
	}
	if f.NotEndsWith != nil {
		negate(query.StringFilter{EndsWith: f.NotEndsWith})
		pos.NotEndsWith = nil
	}
	if f.INotEquals != nil {
		negate(query.StringFilter{IEquals: f.INotEquals})
		pos.INotEquals = nil
	}
	if f.INotContains != nil {
		negate(query.StringFilter{IContains: f.INotContains})
		pos.INotContains = nil
	}
	if f.INotStartsWith != nil {
		negate(query.StringFilter{IStartsWith: f.INotStartsWith})
		pos.INotStartsWith = nil
	}
	if f.INotEndsWith != nil {
		negate(query.StringFilter{IEndsWith: f.INotEndsWith})
		pos.INotEndsWith = nil
	}
	if f.NotIn != nil {
		negate(query.StringFilter{In: f.NotIn})
		pos.NotIn = nil
	}
	if f.INotIn != nil {
		negate(query.StringFilter{IIn: f.INotIn})
		pos.INotIn = nil
	}
	return pos, twins
}

// Int matches an integer column with every operator set in f. In and NotIn take a list: an
// empty In matches no row. An empty filter is an invalid condition.
func Int[T ~int | ~int16 | ~int32 | ~int64](c schema.Col[T], f query.IntFilter) Cond {
	if f.IsEmpty() {
		return invalidCond("Int with an empty filter")
	}
	return Cond{kind: condInt, table: c.Table(), col: c.Name(), num: f}
}

// Numeric matches a numeric column with every operator set in f. A value that is not a
// decimal number, and an empty filter, are invalid conditions.
func Numeric(c schema.Col[pgtype.Numeric], f query.DecimalFilter) Cond {
	if f.IsEmpty() {
		return invalidCond("Numeric with an empty filter")
	}
	for _, v := range []*query.Decimal{f.Equals, f.NotEquals, f.GreaterThan, f.GreaterThanOrEqual, f.LessThan, f.LessThanOrEqual} {
		if v != nil && !v.Valid() {
			return invalidCond(fmt.Sprintf("%q is not a decimal number", string(*v)))
		}
	}
	return Cond{kind: condNumeric, table: c.Table(), col: c.Name(), dec: f}
}

// IntNullable is Int for a column that may be NULL: notEquals and notIn match the NULL rows too.
// Each is the NotOrNull of its positive twin (`equals`, `in`), and the other operators apply as in
// Int.
func IntNullable[T ~int | ~int16 | ~int32 | ~int64](c schema.Col[T], f query.IntFilter) Cond {
	if f.IsEmpty() {
		return invalidCond("IntNullable with an empty filter")
	}
	pos := f
	pos.NotEquals, pos.NotIn = nil, nil
	var cs []Cond
	if !pos.IsEmpty() {
		cs = append(cs, Int(c, pos))
	}
	if f.NotEquals != nil {
		cs = append(cs, NotOrNull(c, Int(c, query.IntFilter{Equals: f.NotEquals})))
	}
	if f.NotIn != nil {
		cs = append(cs, NotOrNull(c, Int(c, query.IntFilter{In: f.NotIn})))
	}
	return And(cs...)
}

// NumericNullable is Numeric for a column that may be NULL: notEquals matches the NULL rows too.
// It is the NotOrNull of equals, and the other operators apply as in Numeric.
func NumericNullable(c schema.Col[pgtype.Numeric], f query.DecimalFilter) Cond {
	if f.IsEmpty() {
		return invalidCond("NumericNullable with an empty filter")
	}
	if f.NotEquals == nil {
		return Numeric(c, f)
	}
	pos := f
	pos.NotEquals = nil
	notEquals := NotOrNull(c, Numeric(c, query.DecimalFilter{Equals: f.NotEquals}))
	if pos.IsEmpty() {
		return notEquals
	}
	return And(Numeric(c, pos), notEquals)
}

// ArrayAny matches the rows whose text or varchar array column has an element that matches f.
// Only Equals, or only In, is `column && list`, which a GIN index on the column serves; any
// other filter reads the elements, and its operators apply to the same element. A not
// operator matches a row with an element that does not match (NotEquals "a" matches {a, b}),
// not a row with no element that matches. An empty filter is an invalid condition.
func ArrayAny(c schema.Col[[]string], f query.StringFilter) Cond {
	if f.IsEmpty() {
		return invalidCond("ArrayAny with an empty filter")
	}
	if f.Equals != nil && onlyEquals(f) {
		return Cond{kind: condArrayOverlap, table: c.Table(), col: c.Name(), val: []string{*f.Equals}}
	}
	if f.In != nil && onlyIn(f) {
		return Cond{kind: condArrayOverlap, table: c.Table(), col: c.Name(), val: slices.Clone(f.In)}
	}
	return Cond{kind: condArrayAny, table: c.Table(), col: c.Name(), str: f}
}

func onlyEquals(f query.StringFilter) bool {
	f.Equals = nil
	return f.IsEmpty()
}

func onlyIn(f query.StringFilter) bool {
	f.In = nil
	return f.IsEmpty()
}

// ArrayContains matches the rows whose text or varchar array column holds every one of vs
// (`column @> list`, served by a GIN index). An empty list is an invalid condition.
func ArrayContains(c schema.Col[[]string], vs []string) Cond {
	if len(vs) == 0 {
		return invalidCond("ArrayContains with an empty list")
	}
	return Cond{kind: condArrayAll, table: c.Table(), col: c.Name(), val: slices.Clone(vs)}
}

// ReadableSession matches the rows whose column is the id of a session the user holds READ on,
// by the rule of the permission graph (rbacstore.ReadableSQL). A zero user is an invalid
// condition. A user that reads every session (rbacstore.Gate.Unrestricted) takes no condition.
func ReadableSession(c schema.Col[entity.SessionID], user entity.UserID) Cond {
	if user == (entity.UserID{}) {
		return invalidCond("ReadableSession without a user")
	}
	return ReadableEntity(c, entity.SessionKind{}.Type(), user)
}

// ReadableEntity matches the rows whose column is the id of an entity of the type typ that the
// user holds READ on, as ReadableSession does for a session.
func ReadableEntity[T any](c schema.Col[T], typ entity.Type, user entity.UserID) Cond {
	if typ == "" || user == (entity.UserID{}) {
		return invalidCond("ReadableEntity without a type or a user")
	}
	return Cond{kind: condReadable, table: c.Table(), col: c.Name(), val: user, typ: typ}
}

// NotOrNull matches the rows where where does not hold and the rows whose column is NULL.
// A column that may be NULL needs it for a not operator: NULL is not any value, and Not alone
// leaves its rows out.
func NotOrNull[T any](c schema.Col[T], where Cond) Cond {
	return Or(IsNull(c), Not(where))
}

// Time matches a timestamp column with every operator set in f: Before and After are
// exclusive. An empty filter is an invalid condition.
func Time(c schema.Col[time.Time], f query.TimeFilter) Cond {
	if f == (query.TimeFilter{}) {
		return invalidCond("Time with an empty filter")
	}
	return Cond{kind: condTime, table: c.Table(), col: c.Name(), tm: f}
}

// TimeNullable is Time for a column that may be NULL: notEquals matches the NULL rows too. It is
// the NotOrNull of equals, and the other operators apply as in Time.
func TimeNullable(c schema.Col[time.Time], f query.TimeFilter) Cond {
	if f == (query.TimeFilter{}) {
		return invalidCond("TimeNullable with an empty filter")
	}
	if f.NotEquals == nil {
		return Time(c, f)
	}
	pos := f
	pos.NotEquals = nil
	notEquals := NotOrNull(c, Time(c, query.TimeFilter{Equals: f.NotEquals}))
	if pos == (query.TimeFilter{}) {
		return notEquals
	}
	return And(Time(c, pos), notEquals)
}

// SettingsColumns are the columns of an entity table with entity extensions: the entity
// extension name and `settings`.
type SettingsColumns struct {
	Name     schema.AnyCol
	Settings schema.Col[entityext.Settings]
}

// SettingsFilter is the equality condition on query keys of a request. Name is the entity
// extension name condition of the request, nil without one.
type SettingsFilter struct {
	Keys  entityext.QueryChecker
	Name  *entityext.Name
	Conds []entityext.KeyValue
}

// SettingsContains matches the rows whose `settings` column contains every condition on a
// query key: `settings @> '{"key": value, ...}'`, which a `jsonb_path_ops` GIN index serves,
// and whose entity extension name is the name of the request, or without one an entity
// extension that declares every key (a row of another entity extension can hold the key but it
// is not a query key there). A key that is not declared, a value of another type, a key given
// twice and an empty list of conditions are invalid conditions (errcode.InvalidInput). The
// condition is AND; for one of a list of values use Or of several.
func SettingsContains(cols SettingsColumns, f SettingsFilter) Cond {
	if len(f.Conds) == 0 {
		return invalidCond("SettingsContains without a condition")
	}
	if err := f.Keys.CheckQuery(f.Name, f.Conds); err != nil {
		if e, ok := err.(*errcode.Error); ok {
			return invalidCond(e.Msg)
		}
		return invalidCond(err.Error())
	}
	doc := make(map[string]json.RawMessage, len(f.Conds))
	for _, kv := range f.Conds {
		v, err := kv.Value.JSON()
		if err != nil {
			return invalidCond(err.Error())
		}
		doc[kv.Key] = v
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return invalidCond(err.Error())
	}
	var names []string
	if f.Name != nil {
		names = []string{string(*f.Name)}
	} else {
		for _, n := range f.Keys.Declaring(f.Conds) {
			names = append(names, string(n))
		}
	}
	contains := Cond{kind: condContains, table: cols.Settings.Table(), col: cols.Settings.Name(), val: string(raw)}
	byName := Cond{kind: condIn, table: cols.Name.Table(), col: cols.Name.Name(), val: names}
	return And(byName, contains)
}

// IsZero reports the zero Cond, no condition. A store that wraps the condition of a related
// row (Reach) wraps only one that is not zero, so an empty condition stays empty.
func (c Cond) IsZero() bool { return c.kind == condNone && c.msg == "" }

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

// Exists matches the rows that have a row in the table of join whose join column equals
// the id of the row, and where matches that child row. It is the base of a to-many nested
// filter. The where condition names the columns of the child table and holds no Exists.
func Exists(join schema.AnyCol, where Cond) Cond {
	return Cond{kind: condExists, table: join.Table(), join: join.Name(), subs: []Cond{where}}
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
	alias  string      // the alias of the table inside a chained Exists; empty is the table name
	entity entity.Type // the entity type of the bad-request error of an invalid condition
}

// ref writes a column of the table of the scope, by its alias inside a chained Exists.
func (sc condScope) ref(col schema.Column) string {
	if sc.alias != "" {
		return ident(schema.Table(sc.alias), col)
	}
	return ident(sc.table, col)
}

func (sc condScope) invalid(format string, args ...any) error {
	return errcode.NewEntity(sc.entity, errcode.Search, errcode.InvalidInput).WithMsg(fmt.Sprintf(format, args...))
}

type builder struct {
	args    []any
	aliases int
}

// alias returns a table alias no other of the statement has.
func (b *builder) alias() string {
	b.aliases++
	return "r" + strconv.Itoa(b.aliases)
}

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
	case condEq, condIn, condIsNull, condMatch, condTime, condContains,
		condInt, condNumeric, condArrayAny, condArrayAll, condArrayOverlap, condReadable:
		if c.table != sc.table {
			return "", foreignColumn(c.table, c.col, sc.table)
		}
	case condNone, condAnd, condOr, condNot, condExists:
	}
	switch c.kind {
	case condNone:
		return "", nil
	case condEq:
		return sc.ref(c.col) + " = " + b.arg(c.val), nil
	case condIn:
		return sc.ref(c.col) + " = ANY(" + b.arg(c.val) + ")", nil
	case condContains:
		return sc.ref(c.col) + " @> " + b.arg(c.val) + "::jsonb", nil
	case condIsNull:
		return sc.ref(c.col) + " IS NULL", nil
	case condInt:
		return intSQL(b, sc.ref(c.col), c.num), nil
	case condNumeric:
		return numericSQL(b, sc.ref(c.col), c.dec), nil
	case condArrayAny:
		return "EXISTS (SELECT 1 FROM unnest(" + sc.ref(c.col) + ") AS _e(v) WHERE " +
			matchSQL(b, "_e.v", c.str) + ")", nil
	case condArrayAll:
		return sc.ref(c.col) + " @> " + b.arg(c.val), nil
	case condArrayOverlap:
		return sc.ref(c.col) + " && " + b.arg(c.val), nil
	case condReadable:
		return rbacstore.ReadableSQL(rbacstore.ReadableRefs{
			ID:   sc.ref(c.col),
			Type: b.arg(string(c.typ)),
			User: b.arg(c.val),
			Bit:  b.arg(int16(rbac.PermissionRead)),
		}), nil
	case condMatch:
		return matchSQL(b, sc.ref(c.col), c.str), nil
	case condTime:
		return timeSQL(b, sc.ref(c.col), c.tm), nil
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
		if c.chain {
			return c.chainSQL(b, sc)
		}
		if sc.nested {
			return "", sc.invalid("Exists inside Exists is not supported")
		}
		if sc.key == "" {
			return "", sc.invalid("Exists needs the id column of the table: a Spec with one id or key column, or Link.ID inside a relation")
		}
		out := "EXISTS (SELECT 1 FROM " + tableIdent(c.table) + " WHERE " +
			ident(c.table, c.join) + " = " + sc.ref(sc.key)
		where, err := c.subs[0].sql(b, condScope{table: c.table, nested: true, entity: sc.entity})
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

// chainSQL writes a chained Exists: the child row whose join column equals the column of the
// table before it, and where holds on the child row.
func (c Cond) chainSQL(b *builder, sc condScope) (string, error) {
	if c.parentTable != sc.table {
		return "", foreignColumn(c.parentTable, c.parent, sc.table)
	}
	alias := b.alias()
	out := "EXISTS (SELECT 1 FROM " + tableIdent(c.table) + " AS " + tableIdent(schema.Table(alias)) + " WHERE " +
		ident(schema.Table(alias), c.join) + " = " + sc.ref(c.parent)
	where, err := c.subs[0].sql(b, condScope{table: c.table, alias: alias, key: c.id, entity: sc.entity})
	if err != nil {
		return "", err
	}
	if where != "" {
		out += " AND " + where
	}
	return out + ")", nil
}

// timeSQL writes the operators of a TimeFilter in a fixed order.
func timeSQL(b *builder, col string, f query.TimeFilter) string {
	ops := []struct {
		v    *time.Time
		verb string
	}{
		{f.After, ">"},
		{f.Before, "<"},
		{f.Equals, "="},
		{f.NotEquals, "<>"},
	}
	var parts []string
	for _, o := range ops {
		if o.v != nil {
			parts = append(parts, col+" "+o.verb+" "+b.arg(*o.v))
		}
	}
	return "(" + strings.Join(parts, " AND ") + ")"
}

// intSQL writes the operators of an IntFilter in a fixed order. The values are bigint, which
// every integer column compares with.
func intSQL(b *builder, col string, f query.IntFilter) string {
	ops := []struct {
		v    *int64
		verb string
	}{
		{f.Equals, "="},
		{f.NotEquals, "<>"},
		{f.GreaterThan, ">"},
		{f.GreaterThanOrEqual, ">="},
		{f.LessThan, "<"},
		{f.LessThanOrEqual, "<="},
	}
	var parts []string
	for _, o := range ops {
		if o.v != nil {
			parts = append(parts, col+" "+o.verb+" "+b.arg(*o.v)+"::bigint")
		}
	}
	if f.In != nil {
		parts = append(parts, col+" = ANY("+b.arg(f.In)+"::bigint[])")
	}
	if f.NotIn != nil {
		parts = append(parts, col+" <> ALL("+b.arg(f.NotIn)+"::bigint[])")
	}
	return "(" + strings.Join(parts, " AND ") + ")"
}

// numericSQL writes the operators of a DecimalFilter in a fixed order. A value is bound as
// text and cast, so it keeps every digit.
func numericSQL(b *builder, col string, f query.DecimalFilter) string {
	ops := []struct {
		v    *query.Decimal
		verb string
	}{
		{f.Equals, "="},
		{f.NotEquals, "<>"},
		{f.GreaterThan, ">"},
		{f.GreaterThanOrEqual, ">="},
		{f.LessThan, "<"},
		{f.LessThanOrEqual, "<="},
	}
	var parts []string
	for _, o := range ops {
		if o.v != nil {
			parts = append(parts, col+" "+o.verb+" "+b.arg(string(*o.v))+"::text::numeric")
		}
	}
	return "(" + strings.Join(parts, " AND ") + ")"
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
	// The case-insensitive list operators lower both sides with the database's lower.
	lower := func(list []string) string {
		return "ARRAY(SELECT lower(x) FROM unnest(" + b.arg(list) + "::text[]) AS x)"
	}
	if f.In != nil {
		parts = append(parts, col+" = ANY("+b.arg(f.In)+"::text[])")
	}
	if f.NotIn != nil {
		parts = append(parts, col+" <> ALL("+b.arg(f.NotIn)+"::text[])")
	}
	if f.IIn != nil {
		parts = append(parts, "lower("+col+") = ANY("+lower(f.IIn)+")")
	}
	if f.INotIn != nil {
		parts = append(parts, "lower("+col+") <> ALL("+lower(f.INotIn)+")")
	}
	return "(" + strings.Join(parts, " AND ") + ")"
}
