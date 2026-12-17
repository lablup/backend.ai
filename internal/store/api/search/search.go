package search

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// DB is the pool or the transaction a search runs on.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Query is one search. Columns are the columns of the Spec table the Scanner reads.
type Query struct {
	Where   Cond
	Order   []OrderBy // nil is the default order, created_at DESC
	Page    query.Page
	Columns []schema.AnyCol
	// Skip leaves out the count (Total) or the rows (Items) of the answer. The zero value
	// reads both. A search that skips both runs no statement.
	Skip query.Skip
}

// Row is the current row of a search. The Scanner calls Scan once.
type Row struct {
	rows    pgx.Row
	tail    []any // targets of the columns the frame selects after the query columns
	scanned *bool
}

// Scan reads the columns of Query.Columns, in order, into dest.
func (r Row) Scan(dest ...any) error {
	all := make([]any, 0, len(dest)+len(r.tail))
	all = append(all, dest...)
	all = append(all, r.tail...)
	*r.scanned = true
	return r.rows.Scan(all...)
}

// Scanner reads a row of a search into T. Scan calls Row.Scan once.
type Scanner[T any] interface {
	Scan(r Row) (T, error)
}

// Searcher runs the searches of one entity: its Spec and the Scanner of a row. Build it in
// the store constructor.
type Searcher[T any] struct {
	spec    *Spec
	scanner Scanner[T]
}

// New returns the Searcher of a Spec.
func New[T any](spec *Spec, scanner Scanner[T]) *Searcher[T] {
	return &Searcher[T]{spec: spec, scanner: scanner}
}

// Global reads the rows of the whole table.
func (r *Searcher[T]) Global(ctx context.Context, conn DB, q Query) (query.Result[T], error) {
	st, err := r.spec.build(q, nil, false)
	if err != nil {
		return query.Result[T]{}, err
	}
	return r.run(ctx, conn, st)
}

// Scoped reads the rows that belong to at least one of the scopes. An empty list is
// an error. A scope of a type the Spec has no Scopes column for is an error.
func (r *Searcher[T]) Scoped(ctx context.Context, conn DB, scopes []entity.RuntimeID, q Query) (query.Result[T], error) {
	st, err := r.spec.build(q, scopes, true)
	if err != nil {
		return query.Result[T]{}, err
	}
	return r.run(ctx, conn, st)
}

// Statement is the SQL text and the bind arguments of a search.
type Statement struct {
	SQL  string
	Args []any
}

// Statement returns the SQL and the arguments of a global search, for a check of its plan.
func (s *Spec) Statement(q Query) (Statement, error) {
	st, err := s.build(q, nil, false)
	if err != nil {
		return Statement{}, err
	}
	return Statement{SQL: st.sql, Args: st.args}, nil
}

// ScopedStatement is Statement of a scoped search.
func (s *Spec) ScopedStatement(scopes []entity.RuntimeID, q Query) (Statement, error) {
	st, err := s.build(q, scopes, true)
	if err != nil {
		return Statement{}, err
	}
	return Statement{SQL: st.sql, Args: st.args}, nil
}

type statement struct {
	sql       string
	args      []any
	countSQL  string
	countArgs []any
	limit     int
	offset    int
	skipTotal bool
	skipItems bool
	// skipCursors is the cursor search's.
	skipCursors bool
}

func (s *Spec) build(q Query, scopes []entity.RuntimeID, scoped bool) (statement, error) {
	var st statement
	if len(q.Columns) == 0 {
		return st, ErrColumnsMissing
	}
	st.skipTotal, st.skipItems = q.Skip.Total, q.Skip.Items
	if err := s.checkPage(q.Page, &st); err != nil {
		return st, err
	}
	keys, err := s.orderKeys(q.Order)
	if err != nil {
		return st, err
	}

	b := &builder{}
	if err := s.checkColumns(q.Columns); err != nil {
		return st, err
	}
	where, err := s.whereParts(b, q.Where, scopes, scoped)
	if err != nil {
		return st, err
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	st.countSQL = "SELECT count(*) FROM " + tableIdent(s.table) + whereSQL
	st.countArgs = slices.Clone(b.args)

	var sel []string
	for _, c := range q.Columns {
		sel = append(sel, ident(s.table, c.Name()))
	}
	if !st.skipTotal {
		sel = append(sel, "("+st.countSQL+")")
	}

	// Row limit + 1 tells whether another row follows.
	limitArg := b.arg(st.limit + 1)
	sqlText := "SELECT " + strings.Join(sel, ", ") + " FROM " + s.fromSQL(keys) + whereSQL +
		" ORDER BY " + orderSQL(keys) + " LIMIT " + limitArg
	if st.offset > 0 {
		sqlText += " OFFSET " + b.arg(st.offset)
	}
	st.sql = sqlText
	st.args = b.args
	return st, nil
}

// fromSQL is the table of the Spec with a LEFT JOIN for each other table the order keys reach.
func (s *Spec) fromSQL(keys []OrderBy) string {
	from := tableIdent(s.table)
	joined := map[schema.Table]bool{}
	for _, k := range keys {
		if k.Ref.Table == s.table || joined[k.Ref.Table] {
			continue
		}
		joined[k.Ref.Table] = true
		j, _ := s.join(k.Ref.Table)
		from += " LEFT JOIN " + tableIdent(j.table()) + " ON " + ident(j.table(), j.Remote.Name()) + " = " + ident(s.table, j.Local.Name())
	}
	return from
}

// orderSQL is the list of the order keys.
func orderSQL(keys []OrderBy) string {
	orderBy := make([]string, 0, len(keys))
	for _, k := range keys {
		orderBy = append(orderBy, keyIdent(k.Ref)+" "+sqlDirection(k.Direction)+nullsLast(k.Ref))
	}
	return strings.Join(orderBy, ", ")
}

func (s *Spec) checkColumns(cols []schema.AnyCol) error {
	for _, c := range cols {
		if c.Table() != s.table {
			return foreignColumn(c.Table(), c.Name(), s.table)
		}
	}
	return nil
}

// whereParts returns the conditions of a search: the scope, the exclusion of the Spec and w.
func (s *Spec) whereParts(b *builder, w Cond, scopes []entity.RuntimeID, scoped bool) ([]string, error) {
	root := condScope{table: s.table, key: s.rootKey(), entity: s.entity}
	var where []string
	if scoped {
		sc, err := s.scopeSQL(b, scopes)
		if err != nil {
			return nil, err
		}
		where = append(where, sc)
	}
	for _, c := range []Cond{s.exclude, w} {
		p, err := c.sql(b, root)
		if err != nil {
			return nil, err
		}
		if p != "" {
			where = append(where, p)
		}
	}
	return where, nil
}

// checkPage validates the paging arguments and records them in st.
func (s *Spec) checkPage(p query.Page, st *statement) error {
	if err := p.Validate(); err != nil {
		return s.invalid("%v", err)
	}
	st.limit = p.EffectiveLimit()
	if st.limit > s.maxLimit {
		return s.invalid("limit %d is over the maximum %d", st.limit, s.maxLimit)
	}
	st.offset = p.EffectiveOffset()
	return nil
}

// orderKeys returns the keys of an order with the id, or the key columns, as the last ones.
func (s *Spec) orderKeys(order []OrderBy) ([]OrderBy, error) {
	if order == nil && s.key != nil {
		keys := make([]OrderBy, 0, len(s.key))
		for _, c := range s.key {
			keys = append(keys, OrderBy{Ref: Col(c), Direction: query.Asc})
		}
		return keys, nil
	}
	if order == nil {
		order = []OrderBy{{Ref: Col(s.createdAt), Direction: query.Desc}}
	}
	if len(order) == 0 {
		return nil, s.invalid("order must not be empty")
	}
	seen := map[Ref]bool{}
	for _, o := range order {
		if o.Direction != query.Asc && o.Direction != query.Desc {
			return nil, s.invalid("unknown order direction %d", o.Direction)
		}
		if o.Ref.Table != s.table {
			if _, ok := s.join(o.Ref.Table); !ok {
				return nil, foreignColumn(o.Ref.Table, o.Ref.Column, s.table)
			}
		}
		if s.key == nil && o.Ref == Col(s.id) {
			return nil, s.invalid("the id is the last order key already")
		}
		if seen[o.Ref] {
			return nil, s.invalid("order column %s.%s is given twice", o.Ref.Table, o.Ref.Column)
		}
		seen[o.Ref] = true
	}
	keys := slices.Clone(order)
	last := keys[len(keys)-1].Direction
	if s.key == nil {
		return append(keys, OrderBy{Ref: Col(s.id), Direction: last}), nil
	}
	for _, c := range s.key {
		if !seen[Col(c)] {
			keys = append(keys, OrderBy{Ref: Col(c), Direction: last})
		}
	}
	return keys, nil
}

func (s *Spec) scopeSQL(b *builder, scopes []entity.RuntimeID) (string, error) {
	if len(scopes) == 0 {
		return "", ErrScopeMissing
	}
	var types []entity.Type
	ids := map[entity.Type][]uuid.UUID{}
	for _, sc := range scopes {
		_, column := s.scopes[sc.Type]
		_, link := s.scopeLinks[sc.Type]
		if !column && !link {
			return "", fmt.Errorf("%w: %s", ErrScopeUnsupported, sc.Type)
		}
		if _, ok := ids[sc.Type]; !ok {
			types = append(types, sc.Type)
		}
		ids[sc.Type] = append(ids[sc.Type], sc.UUID)
	}
	parts := make([]string, 0, len(types))
	for _, t := range types {
		if l, ok := s.scopeLinks[t]; ok {
			p, err := s.linkSQL(b, l, ids[t])
			if err != nil {
				return "", err
			}
			parts = append(parts, p)
			continue
		}
		parts = append(parts, ident(s.table, s.scopes[t].Name())+" = ANY("+b.arg(ids[t])+")")
	}
	return "(" + strings.Join(parts, " OR ") + ")", nil
}

func keyIdent(r Ref) string { return ident(r.Table, r.Column) }

func sqlDirection(d query.Direction) string {
	if d == query.Desc {
		return "DESC"
	}
	return "ASC"
}

// nullsLast places the NULL rows of a nullable order column after the others in both
// directions. A NOT NULL column keeps the default, which an index of the column serves.
func nullsLast(r Ref) string {
	if r.Nullable {
		return " NULLS LAST"
	}
	return ""
}

func (r *Searcher[T]) run(ctx context.Context, conn DB, st statement) (query.Result[T], error) {
	checktx.Reached(ctx)
	res := query.Result[T]{Items: []T{}}
	switch {
	case st.skipItems && st.skipTotal:
		return res, nil
	case st.skipItems:
		// The count alone: no row is read.
		if err := conn.QueryRow(ctx, st.countSQL, st.countArgs...).Scan(&res.Total); err != nil {
			return res, r.spec.translate(err)
		}
		res.HasNext = res.Total > st.offset+st.limit
		res.HasPrevious = st.offset > 0
		return res, nil
	}
	rows, err := conn.Query(ctx, st.sql, st.args...)
	if err != nil {
		return res, r.spec.translate(err)
	}
	pg, err := readRows(rows, st, r.scanner)
	if err != nil {
		return res, r.spec.translate(err)
	}
	if !st.skipTotal && !pg.counted && st.offset > 0 {
		if err := conn.QueryRow(ctx, st.countSQL, st.countArgs...).Scan(&pg.total); err != nil {
			return res, r.spec.translate(err)
		}
	}
	res.Items = pg.items
	res.Total = pg.total
	res.HasNext = pg.more
	res.HasPrevious = st.offset > 0
	return res, nil
}

// rowPage is the rows read for one page. more tells that a row follows them, and
// counted that total was read from a row.
type rowPage[T any] struct {
	items   []T
	total   int
	more    bool
	counted bool
}

// readRows reads the rows of one page. The statement returns at most st.limit+1 rows;
// the one past st.limit is not part of the page.
func readRows[T any](rows pgx.Rows, st statement, scanner Scanner[T]) (rowPage[T], error) {
	var pg rowPage[T]
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (T, error) {
		scanned := false
		total := 0
		var tail []any
		if !st.skipTotal {
			tail = []any{&total}
		}
		item, err := scanner.Scan(Row{rows: row, tail: tail, scanned: &scanned})
		if err != nil {
			return item, err
		}
		if !scanned {
			return item, errors.New("search: the Scanner did not call Row.Scan")
		}
		if !st.skipTotal && !pg.counted {
			pg.total, pg.counted = total, true
		}
		return item, nil
	})
	if err != nil {
		return rowPage[T]{}, err
	}
	if len(items) > st.limit {
		pg.more = true
		items = items[:st.limit]
	}
	pg.items = items
	return pg, nil
}

// translate maps a database error of a search to an errcode error.
func (s *Spec) translate(err error) error {
	return db.TranslateSearchError(err, s.entity)
}

// linkSQL writes the scope of a ScopeLink: an EXISTS over the link table.
func (s *Spec) linkSQL(b *builder, l ScopeLink, ids []uuid.UUID) (string, error) {
	out := "EXISTS (SELECT 1 FROM " + tableIdent(l.Key.Table()) + " WHERE " +
		ident(l.Key.Table(), l.Key.Name()) + " = " + ident(s.table, s.rootKey()) + " AND " +
		ident(l.Scope.Table(), l.Scope.Name()) + " = ANY(" + b.arg(ids) + ")"
	where, err := l.Where.sql(b, condScope{table: l.Key.Table(), nested: true, entity: s.entity})
	if err != nil {
		return "", err
	}
	if where != "" {
		out += " AND " + where
	}
	return out + ")", nil
}
