package usagebucketstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// BulkGet reads buckets by id, one answer per id. The caller needs the READ of the resource
// group of each bucket, or the global READ of the buckets; a bucket that does not exist and one
// the caller may not read are the same failure for a caller that is not a superadmin. A read
// records no audit entry.
func (s *Store) BulkGet(ctx context.Context, ids []uuid.UUID) (query.Partial[uuid.UUID, usagebucket.Bucket], error) {
	return pipeline.ReadBulk(ctx, s.env, &bulkRead{s: s, ids: ids})
}

// bulkRead is the bulk read of BulkGet.
type bulkRead struct {
	s    *Store
	ids  []uuid.UUID
	rows map[uuid.UUID]usagebucket.Bucket
}

func (r *bulkRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: usagebucket.BulkGetOperation(r.s.kind), Kind: rbac.BulkFieldOwners}
}

func (*bulkRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *bulkRead) Items() []uuid.UUID { return r.ids }

func (*bulkRead) Targets(uuid.UUID) []entity.RuntimeID { return nil }

// FieldOwners reads the buckets and returns the resource group of each, the zero RuntimeID for
// a bucket that does not exist.
func (r *bulkRead) FieldOwners(ctx context.Context, tx pgx.Tx, items []uuid.UUID) ([]entity.RuntimeID, error) {
	if err := r.load(ctx, tx, items); err != nil {
		return nil, err
	}
	out := make([]entity.RuntimeID, len(items))
	for i, id := range items {
		if b, ok := r.rows[id]; ok {
			out[i] = b.ResourceGroupID.Runtime()
		}
	}
	return out, nil
}

func (r *bulkRead) Read(ctx context.Context, tx pgx.Tx, id uuid.UUID) (usagebucket.Bucket, error) {
	if r.rows == nil {
		if err := r.load(ctx, tx, []uuid.UUID{id}); err != nil {
			return usagebucket.Bucket{}, err
		}
	}
	b, ok := r.rows[id]
	if !ok {
		return usagebucket.Bucket{}, errcode.NewEntity(r.s.kind.Type(), errcode.Read, errcode.NotFound)
	}
	return b, nil
}

// load reads the buckets of ids with their slots, in two queries.
func (r *bulkRead) load(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	s := r.s
	eqs := make([]search.Cond, len(ids))
	for i, id := range ids {
		eqs[i] = search.Eq(s.cols.id, id)
	}
	n := len(ids)
	res, err := s.searcher.Global(ctx, tx, search.Query{
		Where: search.Or(eqs...), Page: query.Page{Limit: &n}, Columns: s.searchColumns(), Skip: query.Skip{Total: true},
	})
	if err != nil {
		return err
	}
	if err := s.attachSlots(ctx, tx, res.Items); err != nil {
		return err
	}
	r.rows = make(map[uuid.UUID]usagebucket.Bucket, len(res.Items))
	for _, b := range res.Items {
		r.rows[b.ID] = b
	}
	return nil
}
