package agentstore

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/api/agent/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// updateSpec is the row.Updater of the fields an administrator writes.
type updateSpec struct {
	s  *Store
	id entity.AgentID
	in agent.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[agent.Agent], error) {
	p := sqlgen.UpdateAgentSchedulableParams{ID: u.id}
	if u.in.Schedulable != nil {
		p.Schedulable = pgtype.Bool{Bool: *u.in.Schedulable, Valid: true}
	}
	r, found, err := db.Optional(u.s.q.UpdateAgentSchedulable(ctx, tx, p))
	if err != nil {
		return row.Updated[agent.Agent]{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[agent.Agent]{}, nil
	}
	v, err := u.s.complete(ctx, tx, sqlgen.GetAgentRow(r), errcode.Update)
	if err != nil {
		return row.Updated[agent.Agent]{}, err
	}
	return row.Updated[agent.Agent]{Value: v, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of an agent: the runtime object with its observations, then the
// row. The resources, the image relations and the designations go with the row.
type purgeSpec struct {
	s  *Store
	id entity.AgentID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	if _, err := p.s.runtime.PurgeTargets(ctx, tx, []entity.RuntimeID{p.id.Runtime()}); err != nil {
		return false, err
	}
	n, err := p.s.q.DeleteAgent(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, agent.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }

// scanner reads a row of agents. The status and the resources come from fill.
type scanner struct{}

func (scanner) Scan(r search.Row) (agent.Agent, error) {
	var (
		a       agent.Agent
		plugins []byte
		first   pgtype.Timestamptz
		region  pgtype.Text
		addr    pgtype.Text
		public  pgtype.Text
		created time.Time
		updated time.Time
	)
	if err := r.Scan(&a.ID, &a.Name, &a.ResourceGroupID, &a.Schedulable, &first, &region, &addr, &public,
		&a.Architecture, &a.Version, &plugins, &created, &updated); err != nil {
		return agent.Agent{}, err
	}
	a.FirstContactAt, a.Region, a.Addr, a.PublicHost = timePtr(first), textPtr(region), textPtr(addr), textPtr(public)
	a.CreatedAt, a.UpdatedAt = created, updated
	cp, err := decodePlugins(plugins)
	if err != nil {
		return agent.Agent{}, err
	}
	a.ComputePlugins = cp
	return a, nil
}
