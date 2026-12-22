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
// agent, and an image the acting user may not read (the READ of the image) is not in the result.
// A filter with no state condition returns the ready images only, as the image search does.
// A read records no audit entry.
func (s *Store) SearchInstalled(ctx context.Context, id entity.AgentID, in image.SearchInput) (query.Result[image.Image], error) {
	res, err := pipeline.ReadNested(ctx, s.std.Pipeline, installedSearchRead{s: s, agent: id, in: in})
	if err != nil {
		return query.Result[image.Image]{}, err
	}
	if len(res.Failed) > 0 {
		return query.Result[image.Image]{}, res.Failed[0].Err
	}
	if len(res.Successes) == 0 {
		return query.Result[image.Image]{}, errcode.NewEntity(agent.Type(), errcode.Search, errcode.NotFound)
	}
	return res.Successes[0], nil
}

// installedSearchRead is the read of SearchInstalled.
type installedSearchRead struct {
	s     *Store
	agent entity.AgentID
	in    image.SearchInput
}

func (installedSearchRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: agent.InstalledImagesOperation()}
}

func (installedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r installedSearchRead) Parents() []entity.AgentID { return []entity.AgentID{r.agent} }

// Targets are the images installed on the agent; the gate decides the READ of each. It is not
// called for a user that reads every image.
func (r installedSearchRead) Targets(ctx context.Context, tx pgx.Tx, _ []entity.AgentID) ([]entity.RuntimeID, error) {
	ids, err := r.s.q.ListAgentImageIDs(ctx, tx, r.agent)
	if err != nil {
		return nil, db.TranslateError(err, image.EntityType(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r installedSearchRead) Read(ctx context.Context, tx pgx.Tx, _ []entity.AgentID, readable pipeline.Readable) ([]query.Result[image.Image], error) {
	s := r.s
	order, err := search.Resolve(s.spec, s.orders, r.in.Order)
	if err != nil {
		return nil, err
	}
	q := search.Query{Where: installedCond(r.agent, s.withDefaultState(r.in.Filter)), Order: order, Page: r.in.Page, Columns: searchColumns(), Skip: r.in.Skip}
	if !readable.All {
		ids := make([]entity.ImageID, 0, len(readable.IDs))
		for _, rt := range readable.IDs {
			id, err := entity.As[entity.ImageKind](rt)
			if err != nil {
				return nil, errcode.NewEntity(image.EntityType(), errcode.Search, errcode.Internal).Wrap(err)
			}
			ids = append(ids, id)
		}
		q.Where = search.And(q.Where, search.In(schema.ImagesID, ids))
	}
	res, err := s.run(ctx, tx, q, nil)
	if err != nil {
		return nil, err
	}
	return []query.Result[image.Image]{res}, nil
}

// installedCond is the condition that an image is installed on the agent, and matches where.
func installedCond(id entity.AgentID, where search.Cond) search.Cond {
	return search.And(where, search.Reach([]search.Link{{
		Child: schema.AgentImageRelationsImageID, Parent: schema.ImagesID,
		Where: search.Eq(schema.AgentImageRelationsAgentID, id),
	}}, search.Cond{}))
}
