package search

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"
)

// GlobalStream counts the rows of the whole table that match the query and prepares their
// iteration. The page and the skip of the query are not used: the rows come in the order of the
// query, all of them or the first rows up to the limit of Stream.Rows. The iteration holds the
// connection of conn until Rows.Close, so conn runs no other statement meanwhile.
func (r *Searcher[T]) GlobalStream(ctx context.Context, conn DB, q Query) (*Stream[T], error) {
	return r.stream(ctx, conn, q, streamScope{})
}

// ScopedStream is GlobalStream for the rows that belong to at least one of the scopes.
func (r *Searcher[T]) ScopedStream(ctx context.Context, conn DB, scopes []entity.RuntimeID, q Query) (*Stream[T], error) {
	return r.stream(ctx, conn, q, streamScope{ids: scopes, scoped: true})
}

// streamScope is the scopes a stream is limited to; scoped is false for the whole table.
type streamScope struct {
	ids    []entity.RuntimeID
	scoped bool
}

func (r *Searcher[T]) stream(ctx context.Context, conn DB, q Query, sc streamScope) (*Stream[T], error) {
	st, err := r.spec.buildStream(q, sc.ids, sc.scoped)
	if err != nil {
		return nil, err
	}
	checktx.Reached(ctx)
	s := &Stream[T]{searcher: r, conn: conn, st: st}
	if err := conn.QueryRow(ctx, st.countSQL, st.countArgs...).Scan(&s.total); err != nil {
		return nil, r.spec.translate(err)
	}
	return s, nil
}

// streamStatement is the SQL of an iteration with no limit and of the count of its rows.
type streamStatement struct {
	sql       string
	args      []any
	countSQL  string
	countArgs []any
}

// buildStream builds the statements of a stream: the select without a limit, and the count.
func (s *Spec) buildStream(q Query, scopes []entity.RuntimeID, scoped bool) (streamStatement, error) {
	var st streamStatement
	if len(q.Columns) == 0 {
		return st, ErrColumnsMissing
	}
	keys, err := s.orderKeys(q.Order)
	if err != nil {
		return st, err
	}
	if err := s.checkColumns(q.Columns); err != nil {
		return st, err
	}
	b := &builder{}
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
	sel := make([]string, 0, len(q.Columns))
	for _, c := range q.Columns {
		sel = append(sel, ident(s.table, c.Name()))
	}
	st.sql = "SELECT " + strings.Join(sel, ", ") + " FROM " + s.fromSQL(keys) + whereSQL + " ORDER BY " + orderSQL(keys)
	st.args = b.args
	return st, nil
}

// Stream is the count of a search and the iteration of its rows, read in one transaction. It
// implements export.Stream.
type Stream[T any] struct {
	searcher *Searcher[T]
	conn     DB
	st       streamStatement
	total    int
}

// Total is the number of rows the query matches, whatever the limit of Rows.
func (s *Stream[T]) Total() int { return s.total }

// Rows starts the iteration. A limit above zero stops it after that many rows; a negative limit is
// an error.
func (s *Stream[T]) Rows(ctx context.Context, limit int) (export.Rows[T], error) {
	if limit < 0 {
		return nil, s.searcher.spec.invalid("the limit of a stream must not be negative")
	}
	sqlText, args := s.st.sql, s.st.args
	if limit > 0 {
		b := &builder{args: slices.Clone(args)}
		sqlText += " LIMIT " + b.arg(limit)
		args = b.args
	}
	rows, err := s.conn.Query(ctx, sqlText, args...)
	if err != nil {
		return nil, s.searcher.spec.translate(err)
	}
	return &Rows[T]{rows: rows, scanner: s.searcher.scanner, spec: s.searcher.spec}, nil
}

// Rows iterates the rows of a Stream. It implements export.Rows.
type Rows[T any] struct {
	rows    pgx.Rows
	scanner Scanner[T]
	spec    *Spec
	item    T
	err     error
}

// Next reads the next row. It returns false at the end and on an error.
func (r *Rows[T]) Next() bool {
	if r.err != nil || !r.rows.Next() {
		return false
	}
	scanned := false
	item, err := r.scanner.Scan(Row{rows: r.rows, scanned: &scanned})
	switch {
	case err != nil:
		r.err = err
	case !scanned:
		r.err = errors.New("search: the Scanner did not call Row.Scan")
	}
	if r.err != nil {
		return false
	}
	r.item = item
	return true
}

// Item is the row Next read.
func (r *Rows[T]) Item() T { return r.item }

// Err is the error that ended the iteration, nil at the end of the rows.
func (r *Rows[T]) Err() error {
	if r.err != nil {
		return r.spec.translate(r.err)
	}
	if err := r.rows.Err(); err != nil {
		return r.spec.translate(err)
	}
	return nil
}

// Close ends the iteration and frees the connection.
func (r *Rows[T]) Close() { r.rows.Close() }
