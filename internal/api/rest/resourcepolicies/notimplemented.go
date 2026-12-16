package resourcepoliciesrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/resourcepolicies/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

// The operations that replace the resource group assignments of a user, a project and a domain
// are not implemented yet: each answers 501.

// ReplaceUserResourceGroupAssignments is not implemented.
func (h *Handler) ReplaceUserResourceGroupAssignments(_ context.Context, _ gen.ReplaceUserResourceGroupAssignmentsRequestObject) (gen.ReplaceUserResourceGroupAssignmentsResponseObject, error) {
	return nil, notImplemented("ReplaceUserResourceGroupAssignments")
}

// ReplaceProjectResourceGroupAssignments is not implemented.
func (h *Handler) ReplaceProjectResourceGroupAssignments(_ context.Context, _ gen.ReplaceProjectResourceGroupAssignmentsRequestObject) (gen.ReplaceProjectResourceGroupAssignmentsResponseObject, error) {
	return nil, notImplemented("ReplaceProjectResourceGroupAssignments")
}

// ReplaceDomainResourceGroupAssignments is not implemented.
func (h *Handler) ReplaceDomainResourceGroupAssignments(_ context.Context, _ gen.ReplaceDomainResourceGroupAssignmentsRequestObject) (gen.ReplaceDomainResourceGroupAssignmentsResponseObject, error) {
	return nil, notImplemented("ReplaceDomainResourceGroupAssignments")
}

func notImplemented(name string) error {
	return errcode.NewEntity(resourcepolicy.Type(), errcode.Update, errcode.NotImplemented).WithMsg(name + " is not implemented")
}
