package search

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ErrCursorUnsupported is returned by a cursor search of a Spec without ID and
// CreatedAt. It is not caused by a request.
var ErrCursorUnsupported = errors.New("cursor search needs a Spec with ID and CreatedAt")

const cursorVersion = 1

// Cursor is the position of a row in the order (created_at DESC, id DESC).
type Cursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

type cursorJSON struct {
	V  int       `json:"v"`
	T  time.Time `json:"t"`
	ID uuid.UUID `json:"id"`
}

// String returns the cursor as base64url JSON {v, t, id}.
func (c Cursor) String() string {
	raw, err := json.Marshal(cursorJSON{V: cursorVersion, T: c.CreatedAt, ID: c.ID})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// ParseCursor reads the string of Cursor.String. A malformed string is a bad request.
func (s *Spec) ParseCursor(raw string) (Cursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return Cursor{}, s.invalid("malformed cursor")
	}
	var j cursorJSON
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&j); err != nil || j.V != cursorVersion || j.T.IsZero() || j.ID == uuid.Nil {
		return Cursor{}, s.invalid("malformed cursor")
	}
	return Cursor{CreatedAt: j.T, ID: j.ID}, nil
}

// CursorQuery is one cursor search. The order is fixed to created_at DESC, id DESC.
type CursorQuery struct {
	Where   Cond
	After   *Cursor // the rows after this position; nil starts from the newest
	Limit   *int    // nil gives query.DefaultLimit
	Now     time.Time
	Columns []schema.AnyCol
	// Skip leaves out the rows (Items) or the cursors and HasNext (Cursors) of the answer.
	// With Items skipped the statement selects the cursor columns only and the Scanner
	// is not called. A search that skips both runs no statement. Total has no meaning here.
	Skip query.Skip
}

// CursorResult is one page of a cursor search. Next is the cursor of the last item, nil for an
// empty page: the caller keeps the cursor it sent. HasNext tells that a row follows the page.
type CursorResult[T any] struct {
	Items []T
	// Cursors holds the cursor of each row of the page; it has no item when Items is skipped.
	Cursors []Cursor
	Next    *Cursor
	HasNext bool
}

// GlobalCursor reads the rows of the whole table after a cursor. The Spec needs ID and
// CreatedAt. A row created within the settle window of Settle before Now is left out;
// a zero Now is the time of the call.
func (r *Searcher[T]) GlobalCursor(ctx context.Context, db DB, q CursorQuery) (CursorResult[T], error) {
	st, err := r.spec.buildCursor(q, nil, false)
	if err != nil {
		return CursorResult[T]{}, err
	}
	return r.fetchCursor(ctx, db, st)
}

// ScopedCursor reads the rows that belong to at least one of the scopes, as GlobalCursor does.
func (r *Searcher[T]) ScopedCursor(ctx context.Context, db DB, scopes []entity.RuntimeID, q CursorQuery) (CursorResult[T], error) {
	st, err := r.spec.buildCursor(q, scopes, true)
	if err != nil {
		return CursorResult[T]{}, err
	}
	return r.fetchCursor(ctx, db, st)
}

func (r *Searcher[T]) fetchCursor(ctx context.Context, db DB, st statement) (CursorResult[T], error) {
	checktx.Reached(ctx)
	var res CursorResult[T]
	if st.skipItems && st.skipCursors {
		return res, nil
	}
	rows, err := db.Query(ctx, st.sql, st.args...)
	if err != nil {
		return res, r.spec.translate(err)
	}
	var cursors []Cursor
	var items []T
	if st.skipItems {
		cursors, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Cursor, error) {
			var cur Cursor
			err := row.Scan(&cur.CreatedAt, &cur.ID)
			return cur, err
		})
	} else {
		items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (T, error) {
			scanned := false
			var cur Cursor
			item, err := r.scanner.Scan(Row{rows: row, tail: []any{&cur.CreatedAt, &cur.ID}, scanned: &scanned})
			if err != nil {
				return item, err
			}
			if !scanned {
				return item, errors.New("search: the Scanner did not call Row.Scan")
			}
			cursors = append(cursors, cur)
			return item, nil
		})
	}
	if err != nil {
		return res, r.spec.translate(err)
	}
	if len(cursors) > st.limit {
		res.HasNext = true
		cursors = cursors[:st.limit]
		if items != nil {
			items = items[:st.limit]
		}
	}
	res.Items = items
	res.Cursors = cursors
	if len(cursors) > 0 {
		res.Next = &cursors[len(cursors)-1]
	}
	return res, nil
}

func (s *Spec) buildCursor(q CursorQuery, scopes []entity.RuntimeID, scoped bool) (statement, error) {
	var st statement
	if s.id == nil || s.createdAt == nil {
		return st, ErrCursorUnsupported
	}
	if len(q.Columns) == 0 {
		return st, ErrColumnsMissing
	}
	st.skipItems, st.skipCursors = q.Skip.Items, q.Skip.Cursors
	if err := s.checkColumns(q.Columns); err != nil {
		return st, err
	}
	if err := s.checkPage(query.Page{Limit: q.Limit}, &st); err != nil {
		return st, err
	}
	if st.limit < 1 {
		return st, s.invalid("limit must be positive")
	}
	b := &builder{}
	where, err := s.whereParts(b, q.Where, scopes, scoped)
	if err != nil {
		return st, err
	}
	created, id := ident(s.table, s.createdAt.Name()), ident(s.table, s.id.Name())
	if s.settle > 0 {
		now := q.Now
		if now.IsZero() {
			now = time.Now()
		}
		where = append(where, created+" <= "+b.arg(now.Add(-s.settle)))
	}
	if q.After != nil {
		where = append(where, "("+created+", "+id+") < ("+b.arg(q.After.CreatedAt)+", "+b.arg(q.After.ID)+")")
	}
	sel := make([]string, 0, len(q.Columns)+2)
	if !st.skipItems {
		for _, c := range q.Columns {
			sel = append(sel, ident(s.table, c.Name()))
		}
	}
	sel = append(sel, created, id)
	sqlText := "SELECT " + strings.Join(sel, ", ") + " FROM " + tableIdent(s.table)
	if len(where) > 0 {
		sqlText += " WHERE " + strings.Join(where, " AND ")
	}
	// Row limit + 1 tells whether another row follows.
	sqlText += " ORDER BY " + created + " DESC, " + id + " DESC LIMIT " + b.arg(st.limit+1)
	st.sql = sqlText
	st.args = b.args
	return st, nil
}
