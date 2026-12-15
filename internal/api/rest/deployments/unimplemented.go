package deploymentsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// notImplementedDomain is the errcode domain of an operation no Story has written.
const notImplementedDomain errcode.ErrorDomain = "rest"

// notImplemented is the answer of an operation of the tag that is not written yet: the error
// is `rest_<operation>_not-implemented` with status 501.
func notImplemented(op errcode.Operation, name string) error {
	return errcode.NewSystem(notImplementedDomain, op, errcode.NotImplemented).WithMsg(name + " is not implemented")
}

// PartialBulkPurgeDeploymentAccessToken is not implemented yet.
func (h *Handler) PartialBulkPurgeDeploymentAccessToken(_ context.Context, _ gen.PartialBulkPurgeDeploymentAccessTokenRequestObject) (gen.PartialBulkPurgeDeploymentAccessTokenResponseObject, error) {
	return nil, notImplemented(errcode.Purge, "PartialBulkPurgeDeploymentAccessToken")
}

// PurgeDeploymentAccessToken is not implemented yet.
func (h *Handler) PurgeDeploymentAccessToken(_ context.Context, _ gen.PurgeDeploymentAccessTokenRequestObject) (gen.PurgeDeploymentAccessTokenResponseObject, error) {
	return nil, notImplemented(errcode.Purge, "PurgeDeploymentAccessToken")
}

// PartialBulkPurgeDeploymentAutoScalingRule is not implemented yet.
func (h *Handler) PartialBulkPurgeDeploymentAutoScalingRule(_ context.Context, _ gen.PartialBulkPurgeDeploymentAutoScalingRuleRequestObject) (gen.PartialBulkPurgeDeploymentAutoScalingRuleResponseObject, error) {
	return nil, notImplemented(errcode.Purge, "PartialBulkPurgeDeploymentAutoScalingRule")
}

// PartialBulkUpdateDeploymentAutoScalingRule is not implemented yet.
func (h *Handler) PartialBulkUpdateDeploymentAutoScalingRule(_ context.Context, _ gen.PartialBulkUpdateDeploymentAutoScalingRuleRequestObject) (gen.PartialBulkUpdateDeploymentAutoScalingRuleResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkUpdateDeploymentAutoScalingRule")
}

// UpdateDeploymentAutoScalingRule is not implemented yet.
func (h *Handler) UpdateDeploymentAutoScalingRule(_ context.Context, _ gen.UpdateDeploymentAutoScalingRuleRequestObject) (gen.UpdateDeploymentAutoScalingRuleResponseObject, error) {
	return nil, notImplemented(errcode.Update, "UpdateDeploymentAutoScalingRule")
}

// PurgeDeploymentAutoScalingRule is not implemented yet.
func (h *Handler) PurgeDeploymentAutoScalingRule(_ context.Context, _ gen.PurgeDeploymentAutoScalingRuleRequestObject) (gen.PurgeDeploymentAutoScalingRuleResponseObject, error) {
	return nil, notImplemented(errcode.Purge, "PurgeDeploymentAutoScalingRule")
}

// AdminSearchDeploymentRevisions is not implemented yet.
func (h *Handler) AdminSearchDeploymentRevisions(_ context.Context, _ gen.AdminSearchDeploymentRevisionsRequestObject) (gen.AdminSearchDeploymentRevisionsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "AdminSearchDeploymentRevisions")
}

// GetDeploymentRevision is not implemented yet.
func (h *Handler) GetDeploymentRevision(_ context.Context, _ gen.GetDeploymentRevisionRequestObject) (gen.GetDeploymentRevisionResponseObject, error) {
	return nil, notImplemented(errcode.Read, "GetDeploymentRevision")
}

// CreateDeployment is not implemented yet.
func (h *Handler) CreateDeployment(_ context.Context, _ gen.CreateDeploymentRequestObject) (gen.CreateDeploymentResponseObject, error) {
	return nil, notImplemented(errcode.Create, "CreateDeployment")
}

// PartialBulkLinkDeploymentAgent is not implemented yet.
func (h *Handler) PartialBulkLinkDeploymentAgent(_ context.Context, _ gen.PartialBulkLinkDeploymentAgentRequestObject) (gen.PartialBulkLinkDeploymentAgentResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkLinkDeploymentAgent")
}

// PartialBulkUnlinkDeploymentAgent is not implemented yet.
func (h *Handler) PartialBulkUnlinkDeploymentAgent(_ context.Context, _ gen.PartialBulkUnlinkDeploymentAgentRequestObject) (gen.PartialBulkUnlinkDeploymentAgentResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkUnlinkDeploymentAgent")
}

// AdminAggregateDeployments is not implemented yet.
func (h *Handler) AdminAggregateDeployments(_ context.Context, _ gen.AdminAggregateDeploymentsRequestObject) (gen.AdminAggregateDeploymentsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "AdminAggregateDeployments")
}

// MySearchDeployments is not implemented yet.
func (h *Handler) MySearchDeployments(_ context.Context, _ gen.MySearchDeploymentsRequestObject) (gen.MySearchDeploymentsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "MySearchDeployments")
}

// PartialBulkTerminateDeployment is not implemented yet.
func (h *Handler) PartialBulkTerminateDeployment(_ context.Context, _ gen.PartialBulkTerminateDeploymentRequestObject) (gen.PartialBulkTerminateDeploymentResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkTerminateDeployment")
}

// ScopedAggregateDeployments is not implemented yet.
func (h *Handler) ScopedAggregateDeployments(_ context.Context, _ gen.ScopedAggregateDeploymentsRequestObject) (gen.ScopedAggregateDeploymentsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "ScopedAggregateDeployments")
}

// ScopedSearchDeployments is not implemented yet.
func (h *Handler) ScopedSearchDeployments(_ context.Context, _ gen.ScopedSearchDeploymentsRequestObject) (gen.ScopedSearchDeploymentsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "ScopedSearchDeployments")
}

// ListDeploymentStrategies is not implemented yet.
func (h *Handler) ListDeploymentStrategies(_ context.Context, _ gen.ListDeploymentStrategiesRequestObject) (gen.ListDeploymentStrategiesResponseObject, error) {
	return nil, notImplemented(errcode.Search, "ListDeploymentStrategies")
}

// CreateDeploymentAccessToken is not implemented yet.
func (h *Handler) CreateDeploymentAccessToken(_ context.Context, _ gen.CreateDeploymentAccessTokenRequestObject) (gen.CreateDeploymentAccessTokenResponseObject, error) {
	return nil, notImplemented(errcode.Create, "CreateDeploymentAccessToken")
}

// SearchDeploymentAccessTokens is not implemented yet.
func (h *Handler) SearchDeploymentAccessTokens(_ context.Context, _ gen.SearchDeploymentAccessTokensRequestObject) (gen.SearchDeploymentAccessTokensResponseObject, error) {
	return nil, notImplemented(errcode.Search, "SearchDeploymentAccessTokens")
}

// ActivateDeploymentRevision is not implemented yet.
func (h *Handler) ActivateDeploymentRevision(_ context.Context, _ gen.ActivateDeploymentRevisionRequestObject) (gen.ActivateDeploymentRevisionResponseObject, error) {
	return nil, notImplemented(errcode.Update, "ActivateDeploymentRevision")
}

// LinkDeploymentAgent is not implemented yet.
func (h *Handler) LinkDeploymentAgent(_ context.Context, _ gen.LinkDeploymentAgentRequestObject) (gen.LinkDeploymentAgentResponseObject, error) {
	return nil, notImplemented(errcode.Update, "LinkDeploymentAgent")
}

// SearchDeploymentAgents is not implemented yet.
func (h *Handler) SearchDeploymentAgents(_ context.Context, _ gen.SearchDeploymentAgentsRequestObject) (gen.SearchDeploymentAgentsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "SearchDeploymentAgents")
}

// UnlinkDeploymentAgent is not implemented yet.
func (h *Handler) UnlinkDeploymentAgent(_ context.Context, _ gen.UnlinkDeploymentAgentRequestObject) (gen.UnlinkDeploymentAgentResponseObject, error) {
	return nil, notImplemented(errcode.Update, "UnlinkDeploymentAgent")
}

// CreateDeploymentAutoScalingRule is not implemented yet.
func (h *Handler) CreateDeploymentAutoScalingRule(_ context.Context, _ gen.CreateDeploymentAutoScalingRuleRequestObject) (gen.CreateDeploymentAutoScalingRuleResponseObject, error) {
	return nil, notImplemented(errcode.Create, "CreateDeploymentAutoScalingRule")
}

// SearchDeploymentAutoScalingRules is not implemented yet.
func (h *Handler) SearchDeploymentAutoScalingRules(_ context.Context, _ gen.SearchDeploymentAutoScalingRulesRequestObject) (gen.SearchDeploymentAutoScalingRulesResponseObject, error) {
	return nil, notImplemented(errcode.Search, "SearchDeploymentAutoScalingRules")
}

// SearchReplicaGroupsOfDeployment is not implemented yet.
func (h *Handler) SearchReplicaGroupsOfDeployment(_ context.Context, _ gen.SearchReplicaGroupsOfDeploymentRequestObject) (gen.SearchReplicaGroupsOfDeploymentResponseObject, error) {
	return nil, notImplemented(errcode.Search, "SearchReplicaGroupsOfDeployment")
}

// SearchReplicasOfDeployment is not implemented yet.
func (h *Handler) SearchReplicasOfDeployment(_ context.Context, _ gen.SearchReplicasOfDeploymentRequestObject) (gen.SearchReplicasOfDeploymentResponseObject, error) {
	return nil, notImplemented(errcode.Search, "SearchReplicasOfDeployment")
}

// AddDeploymentRevision is not implemented yet.
func (h *Handler) AddDeploymentRevision(_ context.Context, _ gen.AddDeploymentRevisionRequestObject) (gen.AddDeploymentRevisionResponseObject, error) {
	return nil, notImplemented(errcode.Create, "AddDeploymentRevision")
}

// SearchDeploymentRevisionsOfDeployment is not implemented yet.
func (h *Handler) SearchDeploymentRevisionsOfDeployment(_ context.Context, _ gen.SearchDeploymentRevisionsOfDeploymentRequestObject) (gen.SearchDeploymentRevisionsOfDeploymentResponseObject, error) {
	return nil, notImplemented(errcode.Search, "SearchDeploymentRevisionsOfDeployment")
}

// TerminateDeployment is not implemented yet.
func (h *Handler) TerminateDeployment(_ context.Context, _ gen.TerminateDeploymentRequestObject) (gen.TerminateDeploymentResponseObject, error) {
	return nil, notImplemented(errcode.Update, "TerminateDeployment")
}

// GetReplicaGroup is not implemented yet.
func (h *Handler) GetReplicaGroup(_ context.Context, _ gen.GetReplicaGroupRequestObject) (gen.GetReplicaGroupResponseObject, error) {
	return nil, notImplemented(errcode.Read, "GetReplicaGroup")
}

// UpdateReplicaGroup is not implemented yet.
func (h *Handler) UpdateReplicaGroup(_ context.Context, _ gen.UpdateReplicaGroupRequestObject) (gen.UpdateReplicaGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "UpdateReplicaGroup")
}

// AdminSearchReplicas is not implemented yet.
func (h *Handler) AdminSearchReplicas(_ context.Context, _ gen.AdminSearchReplicasRequestObject) (gen.AdminSearchReplicasResponseObject, error) {
	return nil, notImplemented(errcode.Search, "AdminSearchReplicas")
}

// GetReplica is not implemented yet.
func (h *Handler) GetReplica(_ context.Context, _ gen.GetReplicaRequestObject) (gen.GetReplicaResponseObject, error) {
	return nil, notImplemented(errcode.Read, "GetReplica")
}
