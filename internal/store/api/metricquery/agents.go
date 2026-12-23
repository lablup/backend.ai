package metricquerystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// AuthorizeAgents decides the query of node metrics of req for the acting user and returns what
// it allows. A scope the acting user may not read is Forbidden.
func (s *Store) AuthorizeAgents(ctx context.Context, req agentmetric.Request) (agentmetric.Grant, error) {
	switch req.Scope.Kind {
	case agentmetric.ScopeAgent:
		return pipeline.Read(ctx, s.env, agentRead{s: s, req: req})
	case agentmetric.ScopeResourceGroup:
		return pipeline.Read(ctx, s.env, resourceGroupRead{s: s, req: req})
	case agentmetric.ScopeGlobal:
		return pipeline.ReadReadable(ctx, s.env, rbac.BulkOp{Operation: agentmetric.NewReadOperation()}, globalAgentRead{s: s, req: req})
	}
	return agentmetric.Grant{}, agentmetric.Invalid("the scope is not a kind of scope")
}

func agentChoice(asked *datasourceentity.DataSourceID) choice {
	return choice{kind: entity.AgentKind{}.Type(), asked: asked}
}

// agentRead is the decision of an agent scope: its READ.
type agentRead struct {
	s   *Store
	req agentmetric.Request
}

func (r agentRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: rbac.SingleOp{Operation: agentmetric.NewReadOperation()}, ID: r.req.Scope.Runtime()}
}

// ReadTarget is the primary: the link of an agent that was just set applies.
func (agentRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r agentRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (agentmetric.Grant, error) {
	linked, err := r.s.q.AgentSource(ctx, tx, entity.NewID[entity.AgentKind](r.req.Scope.ID))
	if err != nil {
		return agentmetric.Grant{}, translate(err, entity.AgentKind{}.Type())
	}
	source, err := r.s.ofNodes(ctx, tx, nodeSources{choice: agentChoice(r.req.DataSource), linked: linked})
	return agentmetric.Grant{DataSource: source}, err
}

// resourceGroupRead is the decision of a resource group scope: the READ of agents in it.
type resourceGroupRead struct {
	s   *Store
	req agentmetric.Request
}

func (r resourceGroupRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: agentmetric.NewReadOperation()}, Scopes: []entity.RuntimeID{r.req.Scope.Runtime()}}
}

func (resourceGroupRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r resourceGroupRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (agentmetric.Grant, error) {
	source, err := r.s.chosen(ctx, tx, agentChoice(r.req.DataSource))
	return agentmetric.Grant{DataSource: source}, err
}

// globalAgentRead is the read of the global scope. Only an acting user that reads every agent (a
// superadmin, a monitor) passes.
type globalAgentRead struct {
	s   *Store
	req agentmetric.Request
}

func (globalAgentRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (globalAgentRead) Candidates(context.Context, pgx.Tx) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r globalAgentRead) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (agentmetric.Grant, error) {
	if !readable.All {
		return agentmetric.Grant{}, agentmetric.Forbidden()
	}
	source, err := r.s.chosen(ctx, tx, agentChoice(r.req.DataSource))
	return agentmetric.Grant{DataSource: source}, err
}
