package agentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// InstalledImages returns the ids of the images installed on an agent, the newest report
// first. The caller reads the images through the image Ops, which apply the gate of the image
// search, so an image the acting user may not read is not in the list. It needs the READ of
// the agent. A read records no audit entry.
func (s *Store) InstalledImages(ctx context.Context, id entity.AgentID) ([]entity.ImageID, error) {
	return pipeline.Read(ctx, s.std.Pipeline, installedImagesRead{s: s, id: id})
}

type installedImagesRead struct {
	s  *Store
	id entity.AgentID
}

func (r installedImagesRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: agent.InstalledImagesOperation(), ID: r.id.Runtime()}
}

func (installedImagesRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r installedImagesRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]entity.ImageID, error) {
	ids, err := r.s.q.ListAgentImageIDs(ctx, tx, r.id)
	if err != nil {
		return nil, db.TranslateError(err, agent.Type(), errcode.Search)
	}
	return ids, nil
}

// InstalledAgents returns one page of the agents an image is installed on. It needs the
// permission of the global agent search, so only a superadmin or a monitor reads it. A read
// records no audit entry.
func (s *Store) InstalledAgents(ctx context.Context, image entity.ImageID, page query.Page) (query.Result[agent.Agent], error) {
	return pipeline.Read(ctx, s.std.Pipeline, installedAgentsRead{s: s, image: image, page: page})
}

type installedAgentsRead struct {
	s     *Store
	image entity.ImageID
	page  query.Page
}

func (installedAgentsRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: agent.SearchOperation()}
}

func (installedAgentsRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r installedAgentsRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[agent.Agent], error) {
	ids, err := r.s.q.ListImageAgentIDs(ctx, tx, r.image)
	if err != nil {
		return query.Result[agent.Agent]{}, db.TranslateError(err, agent.Type(), errcode.Search)
	}
	q, err := r.s.searchQuery(agent.SearchInput{Page: r.page})
	if err != nil {
		return query.Result[agent.Agent]{}, err
	}
	q.Where = search.In(schema.AgentsID, ids)
	res, err := r.s.searcher.Global(ctx, tx, q)
	if err != nil {
		return query.Result[agent.Agent]{}, err
	}
	if err := r.s.fill(ctx, tx, res.Items, errcode.Search); err != nil {
		return query.Result[agent.Agent]{}, err
	}
	return res, nil
}
