package search

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
)

// DB is the pool or the transaction a search runs on.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Query is one search. Columns are the columns of the Spec table the scan function reads.
type Query struct {
	Where   Cond
	Order   []OrderBy // nil is the default order, created_at DESC
	Page    query.Page
	Columns []schema.Column
}

// Row is the current row of a search. The scan function calls Scan once.
type Row struct {
	rows    pgx.Rows
	total   *int
	keys    []*string
	scanned *bool
}

// Scan reads the columns of Query.Columns, in order, into dest.
func (r Row) Scan(dest ...any) error {
	all := make([]any, 0, len(dest)+1+len(r.keys))
	all = append(all, dest...)
	all = append(all, r.total)
	for i := range r.keys {
		all = append(all, &r.keys[i])
	}
	*r.scanned = true
	return r.rows.Scan(all...)
}

// AdminSearch reads the rows of the whole table.
func AdminSearch[T any](ctx context.Context, db DB, s *Spec, q Query, scan func(Row) (T, error)) (query.Result[T], error) {
	st, err := s.build(q, nil, false)
	if err != nil {
		return query.Result[T]{}, err
	}
	return run(ctx, db, s, st, scan)
}

// ScopedSearch reads the rows that belong to at least one of the scopes. An empty list is
// an error. A scope of a type the Spec has no WithScope for is an error.
func ScopedSearch[T any](ctx context.Context, db DB, s *Spec, scopes []entity.RuntimeID, q Query, scan func(Row) (T, error)) (query.Result[T], error) {
	st, err := s.build(q, scopes, true)
	if err != nil {
		return query.Result[T]{}, err
	}
	return run(ctx, db, s, st, scan)
}

// Statement returns the SQL and the arguments of an admin search, for a check of its plan.
func (s *Spec) Statement(q Query) (string, []any, error) {
	st, err := s.build(q, nil, false)
	if err != nil {
		return "", nil, err
	}
	return st.sql, st.args, nil
}

type direction int

const (
	forward direction = iota
	backward
)

type statement struct {
	sql       string
	args      []any
	countSQL  string
	countArgs []any
	limit     int
	offset    int
	dir       direction
	keys      int // order keys with the id
	hash      string
	hasAfter  bool
	hasBefore bool
	cursorOn  bool
}

func (s *Spec) build(q Query, scopes []entity.RuntimeID, scoped bool) (statement, error) {
	var st statement
	if len(q.Columns) == 0 {
		return st, ErrColumnsMissing
	}
	if err := s.checkPage(q.Page, &st); err != nil {
		return st, err
	}
	keys, err := s.orderKeys(q.Order)
	if err != nil {
		return st, err
	}
	st.keys = len(keys)
	st.hash = orderHash(keys)

	b := &builder{}
	root := condScope{table: s.table, key: s.id, invalid: s.invalid}
	var where []string
	if scoped {
		w, err := s.scopeSQL(b, scopes)
		if err != nil {
			return st, err
		}
		where = append(where, w)
	}
	for _, c := range []Cond{s.exclude, q.Where} {
		w, err := c.sql(b, root)
		if err != nil {
			return st, err
		}
		if w != "" {
			where = append(where, w)
		}
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	st.countSQL = "SELECT count(*) FROM " + tableIdent(s.table) + whereSQL
	st.countArgs = slices.Clone(b.args)

	if st.dir == backward {
		keys = slices.Clone(keys)
		for i := range keys {
			keys[i].Direction = flip(keys[i].Direction)
		}
	}
	cursorSQL := ""
	if st.cursorOn {
		raw := q.Page.After
		if st.dir == backward {
			raw = q.Page.Before
		}
		texts, err := s.decodeCursor(*raw, st.hash, len(keys))
		if err != nil {
			return st, err
		}
		cursorSQL = cursorCond(b, keys, texts)
		if whereSQL == "" {
			whereSQL = " WHERE " + cursorSQL
		} else {
			whereSQL += " AND " + cursorSQL
		}
	}

	var sel []string
	for _, c := range q.Columns {
		sel = append(sel, ident(s.table, c))
	}
	sel = append(sel, "("+st.countSQL+")")
	for _, k := range keys {
		sel = append(sel, keyIdent(k.Ref)+"::text")
	}

	from := tableIdent(s.table)
	joined := map[schema.Table]bool{}
	for _, k := range keys {
		if k.Ref.Table == s.table || joined[k.Ref.Table] {
			continue
		}
		joined[k.Ref.Table] = true
		j, _ := s.join(k.Ref.Table)
		from += " LEFT JOIN " + tableIdent(j.Table) + " ON " + ident(j.Table, j.Remote) + " = " + ident(s.table, j.Local)
	}

	orderBy := make([]string, 0, len(keys))
	for _, k := range keys {
		orderBy = append(orderBy, keyIdent(k.Ref)+" "+sqlDirection(k.Direction))
	}
	// Row limit + 1 tells whether another row follows.
	limitArg := b.arg(st.limit + 1)
	sqlText := "SELECT " + strings.Join(sel, ", ") + " FROM " + from + whereSQL +
		" ORDER BY " + strings.Join(orderBy, ", ") + " LIMIT " + limitArg
	if st.offset > 0 {
		sqlText += " OFFSET " + b.arg(st.offset)
	}
	st.sql = sqlText
	st.args = b.args
	return st, nil
}

// checkPage validates the paging arguments and records the mode in st.
func (s *Spec) checkPage(p query.Page, st *statement) error {
	if err := p.Validate(); err != nil {
		return s.invalid("%v", err)
	}
	st.limit = p.EffectiveLimit()
	if st.limit > s.maxLimit {
		return s.invalid("limit %d is over the maximum %d", st.limit, s.maxLimit)
	}
	st.offset = p.EffectiveOffset()
	st.hasAfter = p.After != nil
	st.hasBefore = p.Before != nil
	if p.Mode() == query.ModeOffset {
		return nil
	}
	fwd := p.First != nil || p.After != nil
	bwd := p.Last != nil || p.Before != nil
	if fwd && bwd {
		return s.invalid("forward and backward cursor arguments cannot be mixed")
	}
	if bwd {
		st.dir = backward
	}
	st.cursorOn = p.After != nil || p.Before != nil
	return nil
}

// orderKeys returns the keys of an order with the id as the last one.
func (s *Spec) orderKeys(order []OrderBy) ([]OrderBy, error) {
	if order == nil {
		order = []OrderBy{{Ref: Col(s.table, s.createdAt), Direction: query.Desc}}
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
				return nil, s.invalid("order reaches table %s that the spec does not join", o.Ref.Table)
			}
		}
		if o.Ref == Col(s.table, s.id) {
			return nil, s.invalid("the id is the last order key already")
		}
		if seen[o.Ref] {
			return nil, s.invalid("order column %s.%s is given twice", o.Ref.Table, o.Ref.Column)
		}
		seen[o.Ref] = true
	}
	keys := slices.Clone(order)
	last := keys[len(keys)-1].Direction
	return append(keys, OrderBy{Ref: Col(s.table, s.id), Direction: last}), nil
}

func (s *Spec) scopeSQL(b *builder, scopes []entity.RuntimeID) (string, error) {
	if len(scopes) == 0 {
		return "", ErrScopeMissing
	}
	var types []entity.Type
	ids := map[entity.Type][]uuid.UUID{}
	for _, sc := range scopes {
		if _, ok := s.scopes[sc.Type]; !ok {
			return "", fmt.Errorf("%w: %s", ErrScopeUnsupported, sc.Type)
		}
		if _, ok := ids[sc.Type]; !ok {
			types = append(types, sc.Type)
		}
		ids[sc.Type] = append(ids[sc.Type], sc.UUID)
	}
	parts := make([]string, 0, len(types))
	for _, t := range types {
		parts = append(parts, ident(s.table, s.scopes[t])+" = ANY("+b.arg(ids[t])+")")
	}
	return "(" + strings.Join(parts, " OR ") + ")", nil
}

// cursorCond writes the condition of the rows after the cursor row in the order of keys:
// (k0 > v0) OR (k0 = v0 AND k1 > v1) OR ...
func cursorCond(b *builder, keys []OrderBy, texts []string) string {
	idents := make([]string, len(keys))
	params := make([]string, len(keys))
	for i, k := range keys {
		idents[i] = keyIdent(k.Ref)
		params[i] = b.arg(texts[i])
	}
	alts := make([]string, 0, len(keys))
	for i, k := range keys {
		op := ">"
		if k.Direction == query.Desc {
			op = "<"
		}
		var conj []string
		for j := range i {
			conj = append(conj, idents[j]+" = "+params[j])
		}
		conj = append(conj, idents[i]+" "+op+" "+params[i])
		alts = append(alts, "("+strings.Join(conj, " AND ")+")")
	}
	return "(" + strings.Join(alts, " OR ") + ")"
}

func keyIdent(r Ref) string { return ident(r.Table, r.Column) }

func flip(d query.Direction) query.Direction {
	if d == query.Asc {
		return query.Desc
	}
	return query.Asc
}

func sqlDirection(d query.Direction) string {
	if d == query.Desc {
		return "DESC"
	}
	return "ASC"
}

func run[T any](ctx context.Context, db DB, s *Spec, st statement, scan func(Row) (T, error)) (query.Result[T], error) {
	var res query.Result[T]
	rows, err := db.Query(ctx, st.sql, st.args...)
	if err != nil {
		return res, s.translate(err)
	}
	items, cursors, total, more, err := readRows(rows, st, scan)
	if err != nil {
		return res, s.translate(err)
	}

	if len(items) == 0 && (st.offset > 0 || st.cursorOn || more) {
		if err := db.QueryRow(ctx, st.countSQL, st.countArgs...).Scan(&total); err != nil {
			return res, s.translate(err)
		}
	}
	if st.dir == backward {
		slices.Reverse(items)
		slices.Reverse(cursors)
	}
	res.Items = items
	res.Total = total
	switch st.dir {
	case backward:
		res.HasPrevious = more
		res.HasNext = st.hasBefore
	default:
		res.HasNext = more
		res.HasPrevious = st.offset > 0 || st.hasAfter
	}
	if n := len(cursors); n > 0 {
		res.StartCursor = cursors[0]
		res.EndCursor = cursors[n-1]
	}
	return res, nil
}

// readRows reads up to st.limit rows. more tells that a row follows them.
func readRows[T any](rows pgx.Rows, st statement, scan func(Row) (T, error)) (items []T, cursors []string, total int, more bool, err error) {
	defer rows.Close()
	for rows.Next() {
		if len(items) == st.limit {
			more = true
			break
		}
		scanned := false
		r := Row{rows: rows, total: new(int), keys: make([]*string, st.keys), scanned: &scanned}
		item, err := scan(r)
		if err != nil {
			return nil, nil, 0, false, err
		}
		if !scanned {
			return nil, nil, 0, false, errors.New("search: the scan function did not call Row.Scan")
		}
		texts := make([]string, st.keys)
		for i, k := range r.keys {
			if k == nil {
				return nil, nil, 0, false, errors.New("search: an order column is NULL; order columns must be NOT NULL")
			}
			texts[i] = *k
		}
		if len(items) == 0 {
			total = *r.total
		}
		items = append(items, item)
		cursors = append(cursors, encodeCursor(st.hash, texts))
	}
	if err := rows.Err(); err != nil {
		return nil, nil, 0, false, err
	}
	return items, cursors, total, more, nil
}

// translate maps a database error of a search to an errcode error.
func (s *Spec) translate(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22") {
		return errcode.NewEntity(s.entity, errcode.Search, errcode.InvalidInput).Wrap(err)
	}
	return postgres.TranslateError(err, s.entity, errcode.Search)
}
