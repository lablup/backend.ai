package standard_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// manyRows is catalogRows that reads several rows at once; it counts the calls of each read
// and fails the first ReadMany when fail is set.
type manyRows struct {
	catalogRows
	many, one int
	fail      error
	ops       []errcode.Operation
}

func (r *manyRows) Read(ctx context.Context, tx pgx.Tx, id entity.DomainID, op errcode.Operation) (string, error) {
	r.one++
	return r.catalogRows.Read(ctx, tx, id, op)
}

func (r *manyRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []entity.DomainID, op errcode.Operation) (map[entity.DomainID]string, error) {
	r.many++
	r.ops = append(r.ops, op)
	if err := r.fail; err != nil {
		r.fail = nil
		return nil, err
	}
	out := map[entity.DomainID]string{}
	for _, id := range ids {
		name, err := r.catalogRows.Read(ctx, tx, id, op)
		if errors.Is(err, errcode.NotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, nil
}

func TestBulkGetReadsBulkRowsTogether(t *testing.T) {
	e := newEnv(t)
	a, b := e.add(t, "a"), e.add(t, "b")
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	list := []entity.DomainID{b, missing, a}
	rows := &manyRows{catalogRows: catalogRows{read: rbac.PermissionRead}}

	got, err := standard.BulkGet(actor(rbac.Superadmin), e.std, rows, list)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Successes, []string{"b", "a"}) || len(got.Failed) != 1 || got.Failed[0].ID != missing || !errors.Is(got.Failed[0].Err, errcode.NotFound) {
		t.Fatalf("bulk get = %+v", got)
	}
	// One read for the request, and a single read for the id with no row.
	if rows.many != 1 || rows.one != 1 || !slices.Equal(rows.ops, []errcode.Operation{errcode.Read}) {
		t.Fatalf("reads = %d many, %d one, %v", rows.many, rows.one, rows.ops)
	}

	// A denied item is not read.
	rows = &manyRows{catalogRows: catalogRows{read: rbac.PermissionRead}}
	got, err = standard.BulkGet(actor(rbac.User), e.std, rows, []entity.DomainID{a, b})
	if err != nil || len(got.Successes) != 0 || len(got.Failed) != 2 || !errors.Is(got.Failed[0].Err, errcode.Forbidden) || rows.many != 0 || rows.one != 0 {
		t.Fatalf("bulk get = %+v, %v; reads = %d, %d", got, err, rows.many, rows.one)
	}

	// A failed read fails its item and the next item reads again.
	rows = &manyRows{catalogRows: catalogRows{read: rbac.PermissionRead}, fail: errors.New("closed")}
	got, err = standard.BulkGet(actor(rbac.Superadmin), e.std, rows, []entity.DomainID{a, b})
	if err != nil || !slices.Equal(got.Successes, []string{"b"}) || len(got.Failed) != 1 || got.Failed[0].ID != a || rows.many != 2 {
		t.Fatalf("bulk get = %+v, %v; reads = %d", got, err, rows.many)
	}

	_, err = standard.BulkGet(actor(rbac.Superadmin), e.std, rows, nil)
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("no item: error = %v, want InvalidInput", err)
	}
}
