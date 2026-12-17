package search

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Partition is a search of the rows of several parents in one statement: Parents are the
// ids of the parents, Column the column of the Spec table that holds a parent id, Query the
// filter, order, page and skip that apply to each parent on its own, and ParentKey names the
// parent of a scanned row. Query.Columns must hold Column.
type Partition[T any, K TypedID] struct {
	Parents   []K
	Column    schema.Col[K]
	Query     Query
	ParentKey ParentKey[T, K]
}

// ParentKey names the parent of a row of a Partition.
type ParentKey[T any, K TypedID] interface {
	ParentOf(item T) K
}

// Partitioned reads one page of rows for each parent of p.Parents. The page, the order and
// the total are those of the parent alone: a row number over the parent cuts the page and a
// count over the parent gives the total, so the statement reads all the parents at once. A
// parent with no row on its page is not in the answer: it has an empty page, and a total of
// zero unless p.Query.Page has an offset, when the total of that parent is read in one more
// statement. A search that skips both the rows and the count runs no statement.
func Partitioned[T any, K TypedID](ctx context.Context, r *Searcher[T], db DB, p Partition[T, K]) (map[K]query.Result[T], error) {
	out := make(map[K]query.Result[T], len(p.Parents))
	s := r.spec
	var st statement
	if len(p.Query.Columns) == 0 {
		return nil, ErrColumnsMissing
	}
	st.skipTotal, st.skipItems = p.Query.Skip.Total, p.Query.Skip.Items
	if err := s.checkPage(p.Query.Page, &st); err != nil {
		return nil, err
	}
	keys, err := s.orderKeys(p.Query.Order)
	if err != nil {
		return nil, err
	}
	if err := s.checkColumns(p.Query.Columns); err != nil {
		return nil, err
	}
	if p.Column.Table() != s.table {
		return nil, foreignColumn(p.Column.Table(), p.Column.Name(), s.table)
	}
	b := &builder{}
	where, err := s.whereParts(b, p.Query.Where, nil, false)
	if err != nil {
		return nil, err
	}
	if len(p.Parents) == 0 || (st.skipItems && st.skipTotal) {
		return out, nil
	}
	ids := make([]uuid.UUID, len(p.Parents))
	byID := make(map[uuid.UUID]K, len(p.Parents))
	for i, k := range p.Parents {
		ids[i] = k.UUID()
		byID[ids[i]] = k
	}
	part := ident(s.table, p.Column.Name())
	where = append(where, part+" = ANY("+b.arg(ids)+")")
	whereSQL := " WHERE " + strings.Join(where, " AND ")
	countArgs := slices.Clone(b.args)

	countSQL := "SELECT " + part + ", count(*) FROM " + tableIdent(s.table) + whereSQL + " GROUP BY " + part
	if st.skipItems {
		totals, err := readTotals(ctx, db, totalsRead[K]{spec: s, sql: countSQL, args: countArgs, byID: byID})
		if err != nil {
			return nil, err
		}
		for k, n := range totals {
			out[k] = query.Result[T]{Items: []T{}, Total: n, HasNext: n > st.offset+st.limit, HasPrevious: st.offset > 0}
		}
		return out, nil
	}

	cols := make([]string, len(p.Query.Columns))
	for i, c := range p.Query.Columns {
		cols[i] = ident(s.table, c.Name())
	}
	outer := make([]string, len(cols))
	for i, c := range p.Query.Columns {
		outer[i] = pgx.Identifier{string(c.Name())}.Sanitize()
	}
	inner := strings.Join(cols, ", ") + ", row_number() OVER (PARTITION BY " + part + " ORDER BY " + orderSQL(keys) + ") AS " + rowNumber
	outerSel := strings.Join(outer, ", ")
	if !st.skipTotal {
		inner += ", count(*) OVER (PARTITION BY " + part + ") AS " + totalName
		outerSel += ", " + totalName
	}
	partOut := pgx.Identifier{string(p.Column.Name())}.Sanitize()
	sqlText := "SELECT " + outerSel + " FROM (SELECT " + inner + " FROM " + s.fromSQL(keys) + whereSQL + ") AS w" +
		" WHERE " + rowNumber + " > " + b.arg(st.offset) + " AND " + rowNumber + " <= " + b.arg(st.offset+st.limit+1) +
		" ORDER BY " + partOut + ", " + rowNumber
	checktx.Reached(ctx)
	rows, err := db.Query(ctx, sqlText, b.args...)
	if err != nil {
		return nil, s.translate(err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (partitionRow[T], error) {
		scanned := false
		var total int
		var tail []any
		if !st.skipTotal {
			tail = []any{&total}
		}
		item, err := r.scanner.Scan(Row{rows: row, tail: tail, scanned: &scanned})
		if err != nil {
			return partitionRow[T]{}, err
		}
		if !scanned {
			return partitionRow[T]{}, errors.New("search: the Scanner did not call Row.Scan")
		}
		return partitionRow[T]{item: item, total: total}, nil
	})
	if err != nil {
		return nil, s.translate(err)
	}
	for _, it := range items {
		k := p.ParentKey.ParentOf(it.item)
		res, ok := out[k]
		if !ok {
			res = query.Result[T]{Items: []T{}, Total: it.total, HasPrevious: st.offset > 0}
		}
		if len(res.Items) == st.limit {
			res.HasNext = true
		} else {
			res.Items = append(res.Items, it.item)
		}
		out[k] = res
	}
	if !st.skipTotal && st.offset > 0 && len(out) < len(p.Parents) {
		// A parent whose rows all lie before the offset has no row on its page and no total.
		totals, err := readTotals(ctx, db, totalsRead[K]{spec: s, sql: countSQL, args: countArgs, byID: byID})
		if err != nil {
			return nil, err
		}
		for k, n := range totals {
			if _, ok := out[k]; !ok {
				out[k] = query.Result[T]{Items: []T{}, Total: n, HasPrevious: true}
			}
		}
	}
	return out, nil
}

const (
	rowNumber = "bai_row_number"
	totalName = "bai_total"
)

type partitionRow[T any] struct {
	item  T
	total int
}

// totalsRead is the grouped count of a partitioned read.
type totalsRead[K TypedID] struct {
	spec *Spec
	sql  string
	args []any
	byID map[uuid.UUID]K
}

// readTotals runs the grouped count: the number of rows of each parent that has one.
func readTotals[K TypedID](ctx context.Context, db DB, t totalsRead[K]) (map[K]int, error) {
	rows, err := db.Query(ctx, t.sql, t.args...)
	if err != nil {
		return nil, t.spec.translate(err)
	}
	type count struct {
		id uuid.UUID
		n  int
	}
	counts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (count, error) {
		var c count
		err := row.Scan(&c.id, &c.n)
		return c, err
	})
	if err != nil {
		return nil, t.spec.translate(err)
	}
	out := make(map[K]int, len(counts))
	for _, c := range counts {
		out[t.byID[c.id]] = c.n
	}
	return out, nil
}
