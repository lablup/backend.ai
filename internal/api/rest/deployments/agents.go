package deploymentsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// LinkDeploymentAgent links an agent to a deployment.
func (h *Handler) LinkDeploymentAgent(ctx context.Context, req gen.LinkDeploymentAgentRequestObject) (gen.LinkDeploymentAgentResponseObject, error) {
	p, err := h.ops.LinkAgent(ctx, deployment.AgentPair{DeploymentID: deploymentID(req.DeploymentId), AgentID: entity.NewID[entity.AgentKind](req.Body.AgentId)})
	if err != nil {
		return nil, err
	}
	return gen.LinkDeploymentAgent200JSONResponse(gen.DeploymentAgent{DeploymentId: p.DeploymentID.UUID(), AgentId: p.AgentID.UUID()}), nil
}

// UnlinkDeploymentAgent removes the link of an agent and a deployment.
func (h *Handler) UnlinkDeploymentAgent(ctx context.Context, req gen.UnlinkDeploymentAgentRequestObject) (gen.UnlinkDeploymentAgentResponseObject, error) {
	p, err := h.ops.UnlinkAgent(ctx, deployment.AgentPair{DeploymentID: deploymentID(req.DeploymentId), AgentID: entity.NewID[entity.AgentKind](req.Body.AgentId)})
	if err != nil {
		return nil, err
	}
	return gen.UnlinkDeploymentAgent200JSONResponse(gen.UnlinkedDeploymentAgent{DeploymentId: p.DeploymentID.UUID(), AgentId: p.AgentID.UUID()}), nil
}

// PartialBulkLinkDeploymentAgent links each pair of the items.
func (h *Handler) PartialBulkLinkDeploymentAgent(ctx context.Context, req gen.PartialBulkLinkDeploymentAgentRequestObject) (gen.PartialBulkLinkDeploymentAgentResponseObject, error) {
	res, err := h.ops.PartialBulkLinkAgent(ctx, pairsOf(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkLinkDeploymentAgentPayload{Successes: make([]gen.DeploymentAgent, 0, len(res.Successes)), Failed: agentFailures(res.Failed)}
	for _, p := range res.Successes {
		out.Successes = append(out.Successes, gen.DeploymentAgent{DeploymentId: p.DeploymentID.UUID(), AgentId: p.AgentID.UUID()})
	}
	return gen.PartialBulkLinkDeploymentAgent200JSONResponse(out), nil
}

// PartialBulkUnlinkDeploymentAgent unlinks each pair of the items.
func (h *Handler) PartialBulkUnlinkDeploymentAgent(ctx context.Context, req gen.PartialBulkUnlinkDeploymentAgentRequestObject) (gen.PartialBulkUnlinkDeploymentAgentResponseObject, error) {
	res, err := h.ops.PartialBulkUnlinkAgent(ctx, pairsOf(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkUnlinkDeploymentAgentPayload{Successes: make([]gen.UnlinkedDeploymentAgent, 0, len(res.Successes)), Failed: agentFailures(res.Failed)}
	for _, p := range res.Successes {
		out.Successes = append(out.Successes, gen.UnlinkedDeploymentAgent{DeploymentId: p.DeploymentID.UUID(), AgentId: p.AgentID.UUID()})
	}
	return gen.PartialBulkUnlinkDeploymentAgent200JSONResponse(out), nil
}

func pairsOf(items []gen.DeploymentAgentPairInput) []deployment.AgentPair {
	out := make([]deployment.AgentPair, len(items))
	for i, it := range items {
		out[i] = deployment.AgentPair{DeploymentID: deploymentID(it.DeploymentId), AgentID: entity.NewID[entity.AgentKind](it.AgentId)}
	}
	return out
}

func agentFailures(failed []deployment.AgentPairFailure) []gen.DeploymentAgentFailure {
	out := make([]gen.DeploymentAgentFailure, len(failed))
	for i, f := range failed {
		out[i] = gen.DeploymentAgentFailure{DeploymentId: f.Pair.DeploymentID.UUID(), AgentId: f.Pair.AgentID.UUID(), Message: deploymentapi.FailureMessage(f.Err)}
	}
	return out
}

// SearchDeploymentAgents reads one page of the agents linked to a deployment.
func (h *Handler) SearchDeploymentAgents(ctx context.Context, req gen.SearchDeploymentAgentsRequestObject) (gen.SearchDeploymentAgentsResponseObject, error) {
	var in deployment.Search[deployment.AgentFilter, deployment.AgentOrder]
	if b := req.Body; b != nil {
		p, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = p
		if f := b.Filter; f != nil {
			in.Filter.AgentID = restfilter.UUID((*restfilter.UUIDInput)(f.AgentId))
			in.Filter.DeploymentID = restfilter.UUID((*restfilter.UUIDInput)(f.DeploymentId))
		}
	}
	res, err := h.ops.SearchAgents(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	out := gen.DeploymentAgentPage{Items: make([]gen.DeploymentAgent, 0, len(res.Items)), TotalCount: res.Total}
	for _, p := range res.Items {
		out.Items = append(out.Items, gen.DeploymentAgent{DeploymentId: p.DeploymentID.UUID(), AgentId: p.AgentID.UUID()})
	}
	return gen.SearchDeploymentAgents200JSONResponse(out), nil
}
