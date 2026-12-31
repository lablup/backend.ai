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
// it allows with the data source. A scope the acting user may not read is Forbidden.
func (s *Store) AuthorizeAgents(ctx context.Context, req agentmetric.Request) (agentDecision, error) {
	switch req.Scope.Kind {
	case agentmetric.ScopeAgent:
		return pipeline.Authorize(ctx, s.env, agentRead{s: s, req: req})
	case agentmetric.ScopeResourceGroup:
		return pipeline.Authorize(ctx, s.env, resourceGroupRead{s: s, req: req})
	case agentmetric.ScopeGlobal:
		return pipeline.Authorize(ctx, s.env, globalAgentRead{s: s, req: req})
	}
	return agentDecision{}, agentmetric.Invalid("the scope is not a kind of scope")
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

func (r agentRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Readable) (agentDecision, error) {
	linked, err := r.s.q.AgentSource(ctx, tx, entity.NewID[entity.AgentKind](r.req.Scope.ID))
	if err != nil {
		return agentDecision{}, translate(err, entity.AgentKind{}.Type())
	}
	source, err := r.s.ofNodes(ctx, tx, nodeSources{choice: agentChoice(r.req.DataSource), linked: linked})
	if err != nil {
		return agentDecision{}, err
	}
	return r.s.agentSource(ctx, tx, agentmetric.Grant{DataSource: source})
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

func (r resourceGroupRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Readable) (agentDecision, error) {
	source, err := r.s.chosen(ctx, tx, agentChoice(r.req.DataSource))
	if err != nil {
		return agentDecision{}, err
	}
	return r.s.agentSource(ctx, tx, agentmetric.Grant{DataSource: source})
}

// globalAgentRead is the decision of the global scope: a superadmin or a monitor.
type globalAgentRead struct {
	s   *Store
	req agentmetric.Request
}

func (globalAgentRead) Requirement() rbac.Requirement {
	return rbac.MonitorReadRequirement{Op: rbac.MonitorReadOp{Operation: agentmetric.NewReadOperation()}}
}

func (globalAgentRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// Candidates are none, so that Read answers a refusal with the error of the metric query.
func (globalAgentRead) Candidates() pipeline.Candidates {
	return noCandidates(rbac.BulkOp{Operation: agentmetric.NewReadOperation()})
}

func (r globalAgentRead) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (agentDecision, error) {
	if !readable.All {
		return agentDecision{}, agentmetric.Forbidden()
	}
	source, err := r.s.chosen(ctx, tx, agentChoice(r.req.DataSource))
	if err != nil {
		return agentDecision{}, err
	}
	return r.s.agentSource(ctx, tx, agentmetric.Grant{DataSource: source})
}
