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

// CreateDeploymentAccessToken is not implemented yet.
func (h *Handler) CreateDeploymentAccessToken(_ context.Context, _ gen.CreateDeploymentAccessTokenRequestObject) (gen.CreateDeploymentAccessTokenResponseObject, error) {
	return nil, notImplemented(errcode.Create, "CreateDeploymentAccessToken")
}

// SearchDeploymentAccessTokens is not implemented yet.
func (h *Handler) SearchDeploymentAccessTokens(_ context.Context, _ gen.SearchDeploymentAccessTokensRequestObject) (gen.SearchDeploymentAccessTokensResponseObject, error) {
	return nil, notImplemented(errcode.Search, "SearchDeploymentAccessTokens")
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
