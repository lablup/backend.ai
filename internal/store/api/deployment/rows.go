package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// deploymentRows is the deployments table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Immediate and standard.Searchable. A deployment has no soft delete, so it is not a
// standard.Lifetime (the row of the entry for an entity with no soft delete in internal/store/KNOWLEDGE.md).
type deploymentRows struct {
	s *Store
	// woke is set by an update that changed a value the worker reads. It is nil for the rows of
	// a call that does not ask.
	woke *bool
}

func (deploymentRows) Type() entity.Type { return deployment.Type() }

func (deploymentRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               deployment.GetOperation(),
		Update:            deployment.UpdateOperation(),
		BulkGet:           deployment.BulkGetOperation(),
		PartialBulkUpdate: deployment.PartialBulkUpdateOperation(),
		Purge:             deployment.PurgeOperation(),
	}
}

func (deploymentRows) ValidateIDs(op errcode.Operation, ids []entity.DeploymentID) error {
	return deployment.ValidateBulkIDs(op, ids)
}

func (r deploymentRows) Read(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, op errcode.Operation) (deployment.Deployment, error) {
	got, err := r.s.q.GetDeployment(ctx, tx, id)
	if err != nil {
		return deployment.Deployment{}, db.TranslateError(err, deployment.Type(), op)
	}
	return r.s.published(ctx, tx, op, toDeployment(got))
}

// ReadMany is Read of several rows in one statement, the read of BulkGet.
func (r deploymentRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []entity.DeploymentID, op errcode.Operation) (map[entity.DeploymentID]deployment.Deployment, error) {
	list := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		list[i] = id.UUID()
	}
	got, err := r.s.q.GetDeployments(ctx, tx, list)
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), op)
	}
	items := make([]deployment.Deployment, len(got))
	for i, row := range got {
		items[i] = toDeployment(sqlgen.GetDeploymentRow(row))
	}
	if err := r.s.publish(ctx, tx, op, items); err != nil {
		return nil, err
	}
	out := make(map[entity.DeploymentID]deployment.Deployment, len(items))
	for _, d := range items {
		out[d.ID] = d
	}
	return out, nil
}

func (deploymentRows) Updatable(cur deployment.Deployment) error {
	return deployment.CheckUpdatable(cur.DesiredState)
}

func (r deploymentRows) UpdateRow(id entity.DeploymentID, in deployment.UpdateInput) row.Updater[deployment.Deployment] {
	return updateSpec{q: r.s.q, store: r.s, id: id, in: in, woke: r.woke}
}

func (deploymentRows) SearchOp() rbac.GlobalOp { return deployment.SearchOperation() }

func (r deploymentRows) Searcher() *search.Searcher[deployment.Deployment] { return r.s.searcher }

func (r deploymentRows) SearchQuery(in deployment.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// Fill sets the current revision of each deployment of a page, the current revision of its
// primary replica group, and what the deployment shows of its ingress frontends, each read in
// one statement for the page.
func (r deploymentRows) Fill(ctx context.Context, tx pgx.Tx, items []deployment.Deployment) error {
	if err := r.s.publish(ctx, tx, errcode.Search, items); err != nil {
		return err
	}
	ids := make([]uuid.UUID, len(items))
	for i, d := range items {
		ids[i] = d.ID.UUID()
	}
	revs, err := r.s.q.ListCurrentRevisions(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, deployment.Type(), errcode.Search)
	}
	current := make(map[uuid.UUID]uuid.UUID, len(revs))
	for _, rev := range revs {
		current[rev.ID.UUID()] = rev.CurrentRevisionID.UUID
	}
	for i := range items {
		if id, ok := current[items[i].ID.UUID()]; ok {
			items[i].CurrentRevisionID = &id
		}
	}
	return nil
}
