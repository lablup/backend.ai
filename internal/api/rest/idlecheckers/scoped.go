package idlecheckersrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/idlecheckerapi"
	"github.com/lablup/backend.ai/internal/api/rest/idlecheckers/gen"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The bindings of an idle checker to a scope: link, unlink, enable and disable of one pair, and
// the partial bulk forms of the last three, for each of the four scope types.

func bindingResponse(b idlechecker.Binding) gen.IdleCheckerBinding {
	return gen.IdleCheckerBinding{
		IdleCheckerId: b.IdleCheckerID.UUID(), ScopeId: b.ScopeID, ScopeType: gen.IdleCheckerScopeType(b.ScopeType),
		Enabled: b.Enabled, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
	}
}

func bindingList(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []gen.IdleCheckerBinding {
	out := make([]gen.IdleCheckerBinding, 0, len(res.Successes))
	for _, b := range res.Successes {
		out = append(out, bindingResponse(b))
	}
	return out
}

func enabledOrDefault(v *bool) bool { return v == nil || *v }

// LinkDomainIdleChecker binds an idle checker to a domain.
func (h *Handler) LinkDomainIdleChecker(ctx context.Context, req gen.LinkDomainIdleCheckerRequestObject) (gen.LinkDomainIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeDomain, ScopeID: req.DomainId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Link(ctx, pair, enabledOrDefault(req.Body.Enabled))
	if err != nil {
		return nil, err
	}
	return gen.LinkDomainIdleChecker200JSONResponse(bindingResponse(b)), nil
}

// UnlinkDomainIdleChecker removes the binding of an idle checker from a domain.
func (h *Handler) UnlinkDomainIdleChecker(ctx context.Context, req gen.UnlinkDomainIdleCheckerRequestObject) (gen.UnlinkDomainIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeDomain, ScopeID: req.DomainId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	if _, err := h.ops.Unlink(ctx, pair); err != nil {
		return nil, err
	}
	return gen.UnlinkDomainIdleChecker200JSONResponse(gen.UnlinkedDomainIdleChecker{DomainId: pair.ScopeID, IdleCheckerId: pair.IdleCheckerID.UUID()}), nil
}

// EnableDomainIdleChecker puts the binding of an idle checker to a domain.
func (h *Handler) EnableDomainIdleChecker(ctx context.Context, req gen.EnableDomainIdleCheckerRequestObject) (gen.EnableDomainIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeDomain, ScopeID: req.DomainId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Enable(ctx, pair)
	if err != nil {
		return nil, err
	}
	return gen.EnableDomainIdleChecker200JSONResponse(bindingResponse(b)), nil
}

// DisableDomainIdleChecker takes the binding of an idle checker to a domain.
func (h *Handler) DisableDomainIdleChecker(ctx context.Context, req gen.DisableDomainIdleCheckerRequestObject) (gen.DisableDomainIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeDomain, ScopeID: req.DomainId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Disable(ctx, pair)
	if err != nil {
		return nil, err
	}
	return gen.DisableDomainIdleChecker200JSONResponse(bindingResponse(b)), nil
}

func domainPairs(items []gen.DomainIdleCheckerPairInput) []idlechecker.Pair {
	out := make([]idlechecker.Pair, len(items))
	for i, it := range items {
		out[i] = idlechecker.Pair{ScopeType: idlechecker.ScopeDomain, ScopeID: it.DomainId, IdleCheckerID: checkerID(it.IdleCheckerId)}
	}
	return out
}

func domainFailures(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []gen.DomainIdleCheckerFailure {
	out := make([]gen.DomainIdleCheckerFailure, 0, len(res.Failed))
	for _, f := range res.Failed {
		out = append(out, gen.DomainIdleCheckerFailure{DomainId: f.ID.ScopeID, IdleCheckerId: f.ID.IdleCheckerID.UUID(), Message: idlecheckerapi.FailureMessage(f.Err)})
	}
	return out
}

// PartialBulkUnlinkDomainIdleChecker unlinks each domain and idle checker pair.
func (h *Handler) PartialBulkUnlinkDomainIdleChecker(ctx context.Context, req gen.PartialBulkUnlinkDomainIdleCheckerRequestObject) (gen.PartialBulkUnlinkDomainIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkUnlink(ctx, idlechecker.ScopeDomain, domainPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUnlinkDomainIdleChecker200JSONResponse(gen.PartialBulkUnlinkDomainIdleCheckerPayload{Successes: domainUnlinked(res), Failed: domainFailures(res)}), nil
}

// PartialBulkEnableDomainIdleChecker enables each domain and idle checker pair.
func (h *Handler) PartialBulkEnableDomainIdleChecker(ctx context.Context, req gen.PartialBulkEnableDomainIdleCheckerRequestObject) (gen.PartialBulkEnableDomainIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkEnable(ctx, idlechecker.ScopeDomain, domainPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkEnableDomainIdleChecker200JSONResponse(gen.PartialBulkEnableDomainIdleCheckerPayload{Successes: bindingList(res), Failed: domainFailures(res)}), nil
}

// PartialBulkDisableDomainIdleChecker disables each domain and idle checker pair.
func (h *Handler) PartialBulkDisableDomainIdleChecker(ctx context.Context, req gen.PartialBulkDisableDomainIdleCheckerRequestObject) (gen.PartialBulkDisableDomainIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkDisable(ctx, idlechecker.ScopeDomain, domainPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDisableDomainIdleChecker200JSONResponse(gen.PartialBulkDisableDomainIdleCheckerPayload{Successes: bindingList(res), Failed: domainFailures(res)}), nil
}

// LinkProjectIdleChecker binds an idle checker to a project.
func (h *Handler) LinkProjectIdleChecker(ctx context.Context, req gen.LinkProjectIdleCheckerRequestObject) (gen.LinkProjectIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeProject, ScopeID: req.ProjectId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Link(ctx, pair, enabledOrDefault(req.Body.Enabled))
	if err != nil {
		return nil, err
	}
	return gen.LinkProjectIdleChecker200JSONResponse(bindingResponse(b)), nil
}

// UnlinkProjectIdleChecker removes the binding of an idle checker from a project.
func (h *Handler) UnlinkProjectIdleChecker(ctx context.Context, req gen.UnlinkProjectIdleCheckerRequestObject) (gen.UnlinkProjectIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeProject, ScopeID: req.ProjectId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	if _, err := h.ops.Unlink(ctx, pair); err != nil {
		return nil, err
	}
	return gen.UnlinkProjectIdleChecker200JSONResponse(gen.UnlinkedProjectIdleChecker{ProjectId: pair.ScopeID, IdleCheckerId: pair.IdleCheckerID.UUID()}), nil
}

// EnableProjectIdleChecker puts the binding of an idle checker to a project.
func (h *Handler) EnableProjectIdleChecker(ctx context.Context, req gen.EnableProjectIdleCheckerRequestObject) (gen.EnableProjectIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeProject, ScopeID: req.ProjectId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Enable(ctx, pair)
	if err != nil {
		return nil, err
	}
	return gen.EnableProjectIdleChecker200JSONResponse(bindingResponse(b)), nil
}

// DisableProjectIdleChecker takes the binding of an idle checker to a project.
func (h *Handler) DisableProjectIdleChecker(ctx context.Context, req gen.DisableProjectIdleCheckerRequestObject) (gen.DisableProjectIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeProject, ScopeID: req.ProjectId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Disable(ctx, pair)
	if err != nil {
		return nil, err
	}
	return gen.DisableProjectIdleChecker200JSONResponse(bindingResponse(b)), nil
}

func projectPairs(items []gen.ProjectIdleCheckerPairInput) []idlechecker.Pair {
	out := make([]idlechecker.Pair, len(items))
	for i, it := range items {
		out[i] = idlechecker.Pair{ScopeType: idlechecker.ScopeProject, ScopeID: it.ProjectId, IdleCheckerID: checkerID(it.IdleCheckerId)}
	}
	return out
}

func projectFailures(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []gen.ProjectIdleCheckerFailure {
	out := make([]gen.ProjectIdleCheckerFailure, 0, len(res.Failed))
	for _, f := range res.Failed {
		out = append(out, gen.ProjectIdleCheckerFailure{ProjectId: f.ID.ScopeID, IdleCheckerId: f.ID.IdleCheckerID.UUID(), Message: idlecheckerapi.FailureMessage(f.Err)})
	}
	return out
}

// PartialBulkUnlinkProjectIdleChecker unlinks each project and idle checker pair.
func (h *Handler) PartialBulkUnlinkProjectIdleChecker(ctx context.Context, req gen.PartialBulkUnlinkProjectIdleCheckerRequestObject) (gen.PartialBulkUnlinkProjectIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkUnlink(ctx, idlechecker.ScopeProject, projectPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUnlinkProjectIdleChecker200JSONResponse(gen.PartialBulkUnlinkProjectIdleCheckerPayload{Successes: projectUnlinked(res), Failed: projectFailures(res)}), nil
}

// PartialBulkEnableProjectIdleChecker enables each project and idle checker pair.
func (h *Handler) PartialBulkEnableProjectIdleChecker(ctx context.Context, req gen.PartialBulkEnableProjectIdleCheckerRequestObject) (gen.PartialBulkEnableProjectIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkEnable(ctx, idlechecker.ScopeProject, projectPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkEnableProjectIdleChecker200JSONResponse(gen.PartialBulkEnableProjectIdleCheckerPayload{Successes: bindingList(res), Failed: projectFailures(res)}), nil
}

// PartialBulkDisableProjectIdleChecker disables each project and idle checker pair.
func (h *Handler) PartialBulkDisableProjectIdleChecker(ctx context.Context, req gen.PartialBulkDisableProjectIdleCheckerRequestObject) (gen.PartialBulkDisableProjectIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkDisable(ctx, idlechecker.ScopeProject, projectPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDisableProjectIdleChecker200JSONResponse(gen.PartialBulkDisableProjectIdleCheckerPayload{Successes: bindingList(res), Failed: projectFailures(res)}), nil
}

// LinkResourceGroupIdleChecker binds an idle checker to a resource_group.
func (h *Handler) LinkResourceGroupIdleChecker(ctx context.Context, req gen.LinkResourceGroupIdleCheckerRequestObject) (gen.LinkResourceGroupIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeResourceGroup, ScopeID: req.ResourceGroupId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Link(ctx, pair, enabledOrDefault(req.Body.Enabled))
	if err != nil {
		return nil, err
	}
	return gen.LinkResourceGroupIdleChecker200JSONResponse(bindingResponse(b)), nil
}

// UnlinkResourceGroupIdleChecker removes the binding of an idle checker from a resource_group.
func (h *Handler) UnlinkResourceGroupIdleChecker(ctx context.Context, req gen.UnlinkResourceGroupIdleCheckerRequestObject) (gen.UnlinkResourceGroupIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeResourceGroup, ScopeID: req.ResourceGroupId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	if _, err := h.ops.Unlink(ctx, pair); err != nil {
		return nil, err
	}
	return gen.UnlinkResourceGroupIdleChecker200JSONResponse(gen.UnlinkedResourceGroupIdleChecker{ResourceGroupId: pair.ScopeID, IdleCheckerId: pair.IdleCheckerID.UUID()}), nil
}

// EnableResourceGroupIdleChecker puts the binding of an idle checker to a resource_group.
func (h *Handler) EnableResourceGroupIdleChecker(ctx context.Context, req gen.EnableResourceGroupIdleCheckerRequestObject) (gen.EnableResourceGroupIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeResourceGroup, ScopeID: req.ResourceGroupId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Enable(ctx, pair)
	if err != nil {
		return nil, err
	}
	return gen.EnableResourceGroupIdleChecker200JSONResponse(bindingResponse(b)), nil
}

// DisableResourceGroupIdleChecker takes the binding of an idle checker to a resource_group.
func (h *Handler) DisableResourceGroupIdleChecker(ctx context.Context, req gen.DisableResourceGroupIdleCheckerRequestObject) (gen.DisableResourceGroupIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeResourceGroup, ScopeID: req.ResourceGroupId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Disable(ctx, pair)
	if err != nil {
		return nil, err
	}
	return gen.DisableResourceGroupIdleChecker200JSONResponse(bindingResponse(b)), nil
}

func resourcegroupPairs(items []gen.ResourceGroupIdleCheckerPairInput) []idlechecker.Pair {
	out := make([]idlechecker.Pair, len(items))
	for i, it := range items {
		out[i] = idlechecker.Pair{ScopeType: idlechecker.ScopeResourceGroup, ScopeID: it.ResourceGroupId, IdleCheckerID: checkerID(it.IdleCheckerId)}
	}
	return out
}

func resourcegroupFailures(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []gen.ResourceGroupIdleCheckerFailure {
	out := make([]gen.ResourceGroupIdleCheckerFailure, 0, len(res.Failed))
	for _, f := range res.Failed {
		out = append(out, gen.ResourceGroupIdleCheckerFailure{ResourceGroupId: f.ID.ScopeID, IdleCheckerId: f.ID.IdleCheckerID.UUID(), Message: idlecheckerapi.FailureMessage(f.Err)})
	}
	return out
}

// PartialBulkUnlinkResourceGroupIdleChecker unlinks each resource_group and idle checker pair.
func (h *Handler) PartialBulkUnlinkResourceGroupIdleChecker(ctx context.Context, req gen.PartialBulkUnlinkResourceGroupIdleCheckerRequestObject) (gen.PartialBulkUnlinkResourceGroupIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkUnlink(ctx, idlechecker.ScopeResourceGroup, resourcegroupPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUnlinkResourceGroupIdleChecker200JSONResponse(gen.PartialBulkUnlinkResourceGroupIdleCheckerPayload{Successes: resourcegroupUnlinked(res), Failed: resourcegroupFailures(res)}), nil
}

// PartialBulkEnableResourceGroupIdleChecker enables each resource_group and idle checker pair.
func (h *Handler) PartialBulkEnableResourceGroupIdleChecker(ctx context.Context, req gen.PartialBulkEnableResourceGroupIdleCheckerRequestObject) (gen.PartialBulkEnableResourceGroupIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkEnable(ctx, idlechecker.ScopeResourceGroup, resourcegroupPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkEnableResourceGroupIdleChecker200JSONResponse(gen.PartialBulkEnableResourceGroupIdleCheckerPayload{Successes: bindingList(res), Failed: resourcegroupFailures(res)}), nil
}

// PartialBulkDisableResourceGroupIdleChecker disables each resource_group and idle checker pair.
func (h *Handler) PartialBulkDisableResourceGroupIdleChecker(ctx context.Context, req gen.PartialBulkDisableResourceGroupIdleCheckerRequestObject) (gen.PartialBulkDisableResourceGroupIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkDisable(ctx, idlechecker.ScopeResourceGroup, resourcegroupPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDisableResourceGroupIdleChecker200JSONResponse(gen.PartialBulkDisableResourceGroupIdleCheckerPayload{Successes: bindingList(res), Failed: resourcegroupFailures(res)}), nil
}

// LinkUserIdleChecker binds an idle checker to a user.
func (h *Handler) LinkUserIdleChecker(ctx context.Context, req gen.LinkUserIdleCheckerRequestObject) (gen.LinkUserIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeUser, ScopeID: req.UserId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Link(ctx, pair, enabledOrDefault(req.Body.Enabled))
	if err != nil {
		return nil, err
	}
	return gen.LinkUserIdleChecker200JSONResponse(bindingResponse(b)), nil
}

// UnlinkUserIdleChecker removes the binding of an idle checker from a user.
func (h *Handler) UnlinkUserIdleChecker(ctx context.Context, req gen.UnlinkUserIdleCheckerRequestObject) (gen.UnlinkUserIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeUser, ScopeID: req.UserId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	if _, err := h.ops.Unlink(ctx, pair); err != nil {
		return nil, err
	}
	return gen.UnlinkUserIdleChecker200JSONResponse(gen.UnlinkedUserIdleChecker{UserId: pair.ScopeID, IdleCheckerId: pair.IdleCheckerID.UUID()}), nil
}

// EnableUserIdleChecker puts the binding of an idle checker to a user.
func (h *Handler) EnableUserIdleChecker(ctx context.Context, req gen.EnableUserIdleCheckerRequestObject) (gen.EnableUserIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeUser, ScopeID: req.UserId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Enable(ctx, pair)
	if err != nil {
		return nil, err
	}
	return gen.EnableUserIdleChecker200JSONResponse(bindingResponse(b)), nil
}

// DisableUserIdleChecker takes the binding of an idle checker to a user.
func (h *Handler) DisableUserIdleChecker(ctx context.Context, req gen.DisableUserIdleCheckerRequestObject) (gen.DisableUserIdleCheckerResponseObject, error) {
	pair := idlechecker.Pair{ScopeType: idlechecker.ScopeUser, ScopeID: req.UserId, IdleCheckerID: checkerID(req.Body.IdleCheckerId)}
	b, err := h.ops.Disable(ctx, pair)
	if err != nil {
		return nil, err
	}
	return gen.DisableUserIdleChecker200JSONResponse(bindingResponse(b)), nil
}

func userPairs(items []gen.UserIdleCheckerPairInput) []idlechecker.Pair {
	out := make([]idlechecker.Pair, len(items))
	for i, it := range items {
		out[i] = idlechecker.Pair{ScopeType: idlechecker.ScopeUser, ScopeID: it.UserId, IdleCheckerID: checkerID(it.IdleCheckerId)}
	}
	return out
}

func userFailures(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []gen.UserIdleCheckerFailure {
	out := make([]gen.UserIdleCheckerFailure, 0, len(res.Failed))
	for _, f := range res.Failed {
		out = append(out, gen.UserIdleCheckerFailure{UserId: f.ID.ScopeID, IdleCheckerId: f.ID.IdleCheckerID.UUID(), Message: idlecheckerapi.FailureMessage(f.Err)})
	}
	return out
}

// PartialBulkUnlinkUserIdleChecker unlinks each user and idle checker pair.
func (h *Handler) PartialBulkUnlinkUserIdleChecker(ctx context.Context, req gen.PartialBulkUnlinkUserIdleCheckerRequestObject) (gen.PartialBulkUnlinkUserIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkUnlink(ctx, idlechecker.ScopeUser, userPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUnlinkUserIdleChecker200JSONResponse(gen.PartialBulkUnlinkUserIdleCheckerPayload{Successes: userUnlinked(res), Failed: userFailures(res)}), nil
}

// PartialBulkEnableUserIdleChecker enables each user and idle checker pair.
func (h *Handler) PartialBulkEnableUserIdleChecker(ctx context.Context, req gen.PartialBulkEnableUserIdleCheckerRequestObject) (gen.PartialBulkEnableUserIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkEnable(ctx, idlechecker.ScopeUser, userPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkEnableUserIdleChecker200JSONResponse(gen.PartialBulkEnableUserIdleCheckerPayload{Successes: bindingList(res), Failed: userFailures(res)}), nil
}

// PartialBulkDisableUserIdleChecker disables each user and idle checker pair.
func (h *Handler) PartialBulkDisableUserIdleChecker(ctx context.Context, req gen.PartialBulkDisableUserIdleCheckerRequestObject) (gen.PartialBulkDisableUserIdleCheckerResponseObject, error) {
	res, err := h.ops.PartialBulkDisable(ctx, idlechecker.ScopeUser, userPairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDisableUserIdleChecker200JSONResponse(gen.PartialBulkDisableUserIdleCheckerPayload{Successes: bindingList(res), Failed: userFailures(res)}), nil
}

func domainUnlinked(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []gen.UnlinkedDomainIdleChecker {
	out := make([]gen.UnlinkedDomainIdleChecker, 0, len(res.Successes))
	for _, b := range res.Successes {
		out = append(out, gen.UnlinkedDomainIdleChecker{DomainId: b.ScopeID, IdleCheckerId: b.IdleCheckerID.UUID()})
	}
	return out
}

func projectUnlinked(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []gen.UnlinkedProjectIdleChecker {
	out := make([]gen.UnlinkedProjectIdleChecker, 0, len(res.Successes))
	for _, b := range res.Successes {
		out = append(out, gen.UnlinkedProjectIdleChecker{ProjectId: b.ScopeID, IdleCheckerId: b.IdleCheckerID.UUID()})
	}
	return out
}

func resourcegroupUnlinked(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []gen.UnlinkedResourceGroupIdleChecker {
	out := make([]gen.UnlinkedResourceGroupIdleChecker, 0, len(res.Successes))
	for _, b := range res.Successes {
		out = append(out, gen.UnlinkedResourceGroupIdleChecker{ResourceGroupId: b.ScopeID, IdleCheckerId: b.IdleCheckerID.UUID()})
	}
	return out
}

func userUnlinked(res query.Partial[idlechecker.Pair, idlechecker.Binding]) []gen.UnlinkedUserIdleChecker {
	out := make([]gen.UnlinkedUserIdleChecker, 0, len(res.Successes))
	for _, b := range res.Successes {
		out = append(out, gen.UnlinkedUserIdleChecker{UserId: b.ScopeID, IdleCheckerId: b.IdleCheckerID.UUID()})
	}
	return out
}
