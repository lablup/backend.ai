package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// globalSearch is the search of the whole table. It reads the current revision of the
// primary replica group of each deployment of the page in the same transaction.
type globalSearch struct {
	s  *Store
	in deployment.SearchInput
}

func (globalSearch) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: deployment.SearchOperation()}
}

func (globalSearch) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (g globalSearch) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[deployment.Deployment], error) {
	q, err := g.s.rows.SearchQuery(g.in)
	if err != nil {
		return query.Result[deployment.Deployment]{}, err
	}
	res, err := g.s.searcher.Global(ctx, tx, q)
	if err != nil {
		return query.Result[deployment.Deployment]{}, err
	}
	ids := make([]uuid.UUID, len(res.Items))
	for i, d := range res.Items {
		ids[i] = d.ID.UUID()
	}
	revs, err := g.s.q.ListCurrentRevisions(ctx, tx, ids)
	if err != nil {
		return query.Result[deployment.Deployment]{}, db.TranslateError(err, deployment.Type(), errcode.Search)
	}
	current := make(map[uuid.UUID]uuid.UUID, len(revs))
	for _, r := range revs {
		current[r.ID.UUID()] = r.CurrentRevisionID.UUID
	}
	for i := range res.Items {
		if id, ok := current[res.Items[i].ID.UUID()]; ok {
			res.Items[i].CurrentRevisionID = &id
		}
	}
	return res, nil
}
