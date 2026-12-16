package resourcepoliciesrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/resourcepolicies/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

// notImplemented is the answer of a Replace route whose store Deps.Assignments does not hold.
func notImplemented(name string) error {
	return errcode.NewEntity(resourcepolicy.Type(), errcode.Update, errcode.NotImplemented).WithMsg(name + " is not implemented")
}

// ReplaceDomainResourceGroupAssignments replaces the assignments of a domain.
func (h *Handler) ReplaceDomainResourceGroupAssignments(ctx context.Context, req gen.ReplaceDomainResourceGroupAssignmentsRequestObject) (gen.ReplaceDomainResourceGroupAssignmentsResponseObject, error) {
	if h.assignments.Domains == nil {
		return nil, notImplemented("ReplaceDomainResourceGroupAssignments")
	}
	res, err := h.assignments.Domains.Replace(ctx, resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{
		ScopeID: entity.NewID[entity.DomainKind](req.DomainId), Items: items(req.Body.Items),
	})
	if err != nil {
		return nil, err
	}
	out := make([]gen.DomainResourceGroupAssignment, len(res))
	for i, a := range res {
		out[i] = gen.DomainResourceGroupAssignment{
			DomainId: a.ScopeID.UUID(), ResourceGroupId: a.ResourceGroupID.UUID(), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
		if a.ResourcePolicyID != nil {
			id := a.ResourcePolicyID.UUID()
			out[i].ResourcePolicyId = &id
		}
		if a.SessionProfileID != nil {
			id := a.SessionProfileID.UUID()
			out[i].SessionProfileId = &id
		}
	}
	return gen.ReplaceDomainResourceGroupAssignments200JSONResponse(out), nil
}

// ReplaceProjectResourceGroupAssignments replaces the assignments of a project.
func (h *Handler) ReplaceProjectResourceGroupAssignments(ctx context.Context, req gen.ReplaceProjectResourceGroupAssignmentsRequestObject) (gen.ReplaceProjectResourceGroupAssignmentsResponseObject, error) {
	if h.assignments.Projects == nil {
		return nil, notImplemented("ReplaceProjectResourceGroupAssignments")
	}
	res, err := h.assignments.Projects.Replace(ctx, resourcegroup.ReplaceAssignmentsInput[entity.ProjectKind]{
		ScopeID: entity.NewID[entity.ProjectKind](req.ProjectId), Items: items(req.Body.Items),
	})
	if err != nil {
		return nil, err
	}
	out := make([]gen.ProjectResourceGroupAssignment, len(res))
	for i, a := range res {
		out[i] = gen.ProjectResourceGroupAssignment{
			ProjectId: a.ScopeID.UUID(), ResourceGroupId: a.ResourceGroupID.UUID(), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
		if a.ResourcePolicyID != nil {
			id := a.ResourcePolicyID.UUID()
			out[i].ResourcePolicyId = &id
		}
		if a.SessionProfileID != nil {
			id := a.SessionProfileID.UUID()
			out[i].SessionProfileId = &id
		}
	}
	return gen.ReplaceProjectResourceGroupAssignments200JSONResponse(out), nil
}

// ReplaceUserResourceGroupAssignments replaces the assignments of a user.
func (h *Handler) ReplaceUserResourceGroupAssignments(ctx context.Context, req gen.ReplaceUserResourceGroupAssignmentsRequestObject) (gen.ReplaceUserResourceGroupAssignmentsResponseObject, error) {
	if h.assignments.Users == nil {
		return nil, notImplemented("ReplaceUserResourceGroupAssignments")
	}
	res, err := h.assignments.Users.Replace(ctx, resourcegroup.ReplaceAssignmentsInput[entity.UserKind]{
		ScopeID: entity.NewID[entity.UserKind](req.UserId), Items: items(req.Body.Items),
	})
	if err != nil {
		return nil, err
	}
	out := make([]gen.UserResourceGroupAssignment, len(res))
	for i, a := range res {
		out[i] = gen.UserResourceGroupAssignment{
			UserId: a.ScopeID.UUID(), ResourceGroupId: a.ResourceGroupID.UUID(), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
		if a.ResourcePolicyID != nil {
			id := a.ResourcePolicyID.UUID()
			out[i].ResourcePolicyId = &id
		}
		if a.SessionProfileID != nil {
			id := a.SessionProfileID.UUID()
			out[i].SessionProfileId = &id
		}
	}
	return gen.ReplaceUserResourceGroupAssignments200JSONResponse(out), nil
}

func items(in []gen.ResourceGroupAssignmentInput) []resourcegroup.AssignmentItem {
	out := make([]resourcegroup.AssignmentItem, len(in))
	for i, it := range in {
		out[i] = resourcegroup.AssignmentItem{ResourceGroupID: entity.NewID[entity.ResourceGroupKind](it.ResourceGroupId)}
		if it.ResourcePolicyId != nil {
			id := entity.NewID[entity.ResourcePolicyKind](*it.ResourcePolicyId)
			out[i].ResourcePolicyID = &id
		}
		if it.SessionProfileId != nil {
			id := entity.NewID[entity.SessionProfileKind](*it.SessionProfileId)
			out[i].SessionProfileID = &id
		}
	}
	return out
}
