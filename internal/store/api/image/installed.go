package imagestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// SearchInstalled searches the images installed on an agent (the rows of agent_image_relations
// of the agent) with the filter, the order and the page of the input. It needs the READ of the
// agent, and an image the acting user may not read (the READ of BulkGet) is not in the result.
// The images are not limited to the ready ones: a filter with no state condition returns the
// installed images of every state, as BulkGet reads them. A read records no audit entry.
func (s *Store) SearchInstalled(ctx context.Context, id entity.AgentID, in image.SearchInput) (query.Result[image.Image], error) {
	return pipeline.Read(ctx, s.std.Pipeline, installedSearchRead{s: s, agent: id, in: in})
}

// installedSearchRead is the read of SearchInstalled.
type installedSearchRead struct {
	s     *Store
	agent entity.AgentID
	in    image.SearchInput
}

func (r installedSearchRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: agent.InstalledImagesOperation(), ID: r.agent.Runtime()}
}

func (installedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r installedSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[image.Image], error) {
	s := r.s
	order, err := search.Resolve(s.spec, s.orders, r.in.Order)
	if err != nil {
		return query.Result[image.Image]{}, err
	}
	q := search.Query{Where: installedCond(r.agent, s.filterCond(r.in.Filter)), Order: order, Page: r.in.Page, Columns: searchColumns(), Skip: r.in.Skip}
	readable, err := s.readableInstalled(ctx, tx, r.agent)
	if err != nil {
		return query.Result[image.Image]{}, err
	}
	if readable != nil {
		q.Where = search.And(q.Where, search.In(schema.ImagesID, *readable))
	}
	return s.run(ctx, tx, q, nil)
}

// installedCond is the condition that an image is installed on the agent, and matches where.
func installedCond(id entity.AgentID, where search.Cond) search.Cond {
	return search.And(where, search.Reach([]search.Link{{
		Child: schema.AgentImageRelationsImageID, Parent: schema.ImagesID,
		Where: search.Eq(schema.AgentImageRelationsAgentID, id),
	}}, search.Cond{}))
}

// readableInstalled returns the installed images of the agent that the acting user may read, or
// nil when the user reads every image (a superadmin, a monitor): the decision is the one of
// BulkGet.
func (s *Store) readableInstalled(ctx context.Context, tx pgx.Tx, id entity.AgentID) (*[]entity.ImageID, error) {
	op := image.BulkGetOperation()
	all, err := s.gate.Unrestricted(ctx, op.Operation)
	if err != nil || all {
		return nil, err
	}
	ids, err := s.q.ListAgentImageIDs(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, image.EntityType(), errcode.Search)
	}
	targets := make([]entity.RuntimeID, len(ids))
	for i, v := range ids {
		targets[i] = v.Runtime()
	}
	decision, err := s.gate.Bulk(ctx, tx, op, targets)
	if err != nil {
		return nil, err
	}
	allowed := make([]entity.ImageID, 0, len(decision.Allowed))
	for _, t := range decision.Allowed {
		v, err := entity.As[entity.ImageKind](t)
		if err != nil {
			return nil, errcode.NewEntity(image.EntityType(), errcode.Search, errcode.Internal).Wrap(err)
		}
		allowed = append(allowed, v)
	}
	return &allowed, nil
}
