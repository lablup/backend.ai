package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// initAgents builds the search of the agents of a deployment.
func (s *Store) initAgents() error {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.AgentDeploymentRelations,
		Entity: deployment.Type(),
		Key:    []schema.AnyCol{schema.AgentDeploymentRelationsDeploymentID, schema.AgentDeploymentRelationsAgentID},
		Scopes: map[entity.Type]schema.AnyCol{deployment.Type(): schema.AgentDeploymentRelationsDeploymentID},
	})
	if err != nil {
		return err
	}
	s.agentSpec = spec
	s.agentSearcher = search.New(spec, agentScanner{})
	s.agentOrders = search.OrderMap[deployment.AgentOrder]{deployment.OrderAgentID: search.Col(schema.AgentDeploymentRelationsAgentID)}
	return nil
}

type agentScanner struct{}

func (agentScanner) Scan(r search.Row) (deployment.Agent, error) {
	var a deployment.Agent
	err := r.Scan(&a.DeploymentID, &a.AgentID)
	return a, err
}

// SearchAgents searches the agents linked to one deployment. The caller needs the READ of the
// deployment. A read records no audit entry.
func (s *Store) SearchAgents(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.AgentFilter, deployment.AgentOrder]) (query.Result[deployment.Agent], error) {
	order, err := search.Resolve(s.agentSpec, s.agentOrders, in.Order)
	if err != nil {
		return query.Result[deployment.Agent]{}, err
	}
	var conds []search.Cond
	if f := in.Filter.AgentID; f != nil {
		conds = append(conds, uuidFilterCond(schema.AgentDeploymentRelationsAgentID, *f, entity.NewID[entity.AgentKind], false))
	}
	if f := in.Filter.DeploymentID; f != nil {
		conds = append(conds, uuidFilterCond(schema.AgentDeploymentRelationsDeploymentID, *f, entity.NewID[entity.DeploymentKind], false))
	}
	where := search.And(conds...)
	q := search.Query{Where: where, Order: order, Page: in.Page, Skip: in.Skip,
		Columns: []schema.AnyCol{schema.AgentDeploymentRelationsDeploymentID, schema.AgentDeploymentRelationsAgentID}}
	run := searchOf[deployment.Agent]{searcher: s.agentSearcher}.scoped(toRuntime(id), q)
	return pipeline.Read(ctx, s.std.Pipeline, childRead[deployment.Agent]{req: rbac.SingleRequirement{Op: deployment.SearchAgentsOperation(), ID: id.Runtime()}, run: run})
}

// LinkAgent links an agent to a deployment, with the UPDATE of the deployment and the READ of
// the agent. The agent has to be in the resource group of the deployment, and a deployment
// whose termination is requested is a conflict. A pair that is linked already stays. After the
// commit it wakes the worker.
func (s *Store) LinkAgent(ctx context.Context, p deployment.AgentPair) (deployment.AgentPair, error) {
	var changed bool
	got, err := pipeline.Write(ctx, s.std.Pipeline, agentWrite{s: s, pair: p, link: true, changed: &changed})
	if err != nil {
		return got, err
	}
	if changed {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return got, nil
}

// UnlinkAgent removes the link of an agent and a deployment. A pair that is not linked is not
// found.
func (s *Store) UnlinkAgent(ctx context.Context, p deployment.AgentPair) (deployment.AgentPair, error) {
	var changed bool
	got, err := pipeline.Write(ctx, s.std.Pipeline, agentWrite{s: s, pair: p, changed: &changed})
	if err != nil {
		return got, err
	}
	if changed {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return got, nil
}

// PartialBulkLinkAgent links each pair, each in its own transaction. A pair that fails is in
// Failed and does not undo the others.
func (s *Store) PartialBulkLinkAgent(ctx context.Context, pairs []deployment.AgentPair) (deployment.AgentPairs, error) {
	return s.bulkAgents(ctx, pairs, errcode.Update, s.LinkAgent)
}

// PartialBulkUnlinkAgent unlinks each pair, each in its own transaction.
func (s *Store) PartialBulkUnlinkAgent(ctx context.Context, pairs []deployment.AgentPair) (deployment.AgentPairs, error) {
	return s.bulkAgents(ctx, pairs, errcode.Update, s.UnlinkAgent)
}

func (s *Store) bulkAgents(ctx context.Context, pairs []deployment.AgentPair, op errcode.Operation, one func(context.Context, deployment.AgentPair) (deployment.AgentPair, error)) (deployment.AgentPairs, error) {
	if len(pairs) == 0 || len(pairs) > deployment.MaxBulkItems {
		return deployment.AgentPairs{}, invalidChild(op, "a bulk operation takes from 1 to 100 pairs")
	}
	var out deployment.AgentPairs
	for _, p := range pairs {
		got, err := one(ctx, p)
		if err != nil {
			out.Failed = append(out.Failed, deployment.AgentPairFailure{Pair: p, Err: err})
			continue
		}
		out.Successes = append(out.Successes, got)
	}
	return out, nil
}

// agentWrite is the write of LinkAgent and UnlinkAgent.
type agentWrite struct {
	s    *Store
	pair deployment.AgentPair
	link bool
	// changed is set when the write added or removed a link.
	changed *bool
}

func (w agentWrite) op() rbac.SingleOp {
	if w.link {
		return deployment.LinkAgentOperation()
	}
	return deployment.UnlinkAgentOperation()
}

func (w agentWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: w.op(), ID: w.pair.DeploymentID.Runtime()}
}

// References is the READ of the agent a link names.
func (w agentWrite) References() []rbac.Requirement {
	if !w.link {
		return nil
	}
	return []rbac.Requirement{rbac.SingleRequirement{Op: deployment.ReadAgentOperation(errcode.Update), ID: w.pair.AgentID.Runtime()}}
}

func (w agentWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.AgentPair, error) {
	typ, op, q := deployment.Type(), errcode.Update, w.s.q
	dep, found, err := db.Optional(q.DeploymentResourceGroup(ctx, tx, w.pair.DeploymentID))
	switch {
	case err != nil:
		return w.pair, db.TranslateError(err, typ, op)
	case !found:
		return w.pair, deployment.NotFound(op)
	}
	if err := deployment.CheckActivatable(op, deployment.DesiredState(dep.DesiredState)); err != nil {
		return w.pair, err
	}
	if !w.link {
		n, err := q.DeleteDeploymentAgent(ctx, tx, sqlgen.DeleteDeploymentAgentParams{DeploymentID: w.pair.DeploymentID, AgentID: w.pair.AgentID})
		if err != nil {
			return w.pair, db.TranslateError(err, typ, op)
		}
		if n == 0 {
			return w.pair, deployment.NotFound(op)
		}
		*w.changed = true
		return w.pair, nil
	}
	group, found, err := db.Optional(q.AgentExists(ctx, tx, w.pair.AgentID))
	switch {
	case err != nil:
		return w.pair, db.TranslateError(err, typ, op)
	case !found:
		return w.pair, invalidChild(op, "the agent does not exist")
	case group != dep.ResourceGroupID:
		return w.pair, invalidChild(op, "the agent is not in the resource group of the deployment")
	}
	n, err := q.InsertDeploymentAgent(ctx, tx, sqlgen.InsertDeploymentAgentParams{DeploymentID: w.pair.DeploymentID, AgentID: w.pair.AgentID})
	if err != nil {
		return w.pair, db.TranslateError(err, typ, op)
	}
	*w.changed = n > 0
	return w.pair, nil
}
