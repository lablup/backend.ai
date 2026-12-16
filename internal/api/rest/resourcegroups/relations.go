package resourcegroupsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/api/rest/resourcegroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// LinkDomainResourceGroup relates one domain and one resource group.
func (h *Handler) LinkDomainResourceGroup(ctx context.Context, req gen.LinkDomainResourceGroupRequestObject) (gen.LinkDomainResourceGroupResponseObject, error) {
	r, err := h.domains.Link(ctx, domainRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkDomainResourceGroup200JSONResponse(domainResponse(r)), nil
}

// UnlinkDomainResourceGroup unrelates one domain and one resource group.
func (h *Handler) UnlinkDomainResourceGroup(ctx context.Context, req gen.UnlinkDomainResourceGroupRequestObject) (gen.UnlinkDomainResourceGroupResponseObject, error) {
	r, err := h.domains.Unlink(ctx, domainRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkDomainResourceGroup200JSONResponse(gen.UnlinkedDomainResourceGroup(domainResponse(r))), nil
}

// PartialBulkLinkDomainResourceGroup relates each domain and resource group pair.
func (h *Handler) PartialBulkLinkDomainResourceGroup(ctx context.Context, req gen.PartialBulkLinkDomainResourceGroupRequestObject) (gen.PartialBulkLinkDomainResourceGroupResponseObject, error) {
	res, err := h.domains.PartialBulkLink(ctx, domainRelations(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkLinkDomainResourceGroupPayload{
		Successes: make([]gen.DomainResourceGroup, 0, len(res.Successes)),
		Failed:    domainFailures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, domainResponse(r))
	}
	return gen.PartialBulkLinkDomainResourceGroup200JSONResponse(out), nil
}

// PartialBulkUnlinkDomainResourceGroup unrelates each domain and resource group pair.
func (h *Handler) PartialBulkUnlinkDomainResourceGroup(ctx context.Context, req gen.PartialBulkUnlinkDomainResourceGroupRequestObject) (gen.PartialBulkUnlinkDomainResourceGroupResponseObject, error) {
	res, err := h.domains.PartialBulkUnlink(ctx, domainRelations(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkUnlinkDomainResourceGroupPayload{
		Successes: make([]gen.UnlinkedDomainResourceGroup, 0, len(res.Successes)),
		Failed:    domainFailures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, gen.UnlinkedDomainResourceGroup(domainResponse(r)))
	}
	return gen.PartialBulkUnlinkDomainResourceGroup200JSONResponse(out), nil
}

// AdminSearchDomainResourceGroups reads one page of the relations of every domain.
func (h *Handler) AdminSearchDomainResourceGroups(ctx context.Context, req gen.AdminSearchDomainResourceGroupsRequestObject) (gen.AdminSearchDomainResourceGroupsResponseObject, error) {
	var in resourcegroup.RelationSearchInput[entity.DomainKind]
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = adminDomainFilter(*b.Filter)
		}
	}
	res, err := h.domains.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.DomainResourceGroupPage{Items: make([]gen.DomainResourceGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, domainResponse(r))
	}
	return gen.AdminSearchDomainResourceGroups200JSONResponse(out), nil
}

func domainResponse(r resourcegroup.Relation[entity.DomainKind]) gen.DomainResourceGroup {
	return gen.DomainResourceGroup{DomainId: r.ScopeID.UUID(), ResourceGroupId: r.ResourceGroupID.UUID()}
}

func domainRelation(it gen.DomainResourceGroupPairInput) resourcegroup.Relation[entity.DomainKind] {
	return resourcegroup.Relation[entity.DomainKind]{ScopeID: entity.NewID[entity.DomainKind](it.DomainId), ResourceGroupID: groupID(it.ResourceGroupId)}
}

func domainRelations(items []gen.DomainResourceGroupPairInput) []resourcegroup.Relation[entity.DomainKind] {
	out := make([]resourcegroup.Relation[entity.DomainKind], len(items))
	for i, it := range items {
		out[i] = domainRelation(it)
	}
	return out
}

func domainFailures(failed []query.Failure[resourcegroup.Relation[entity.DomainKind]]) []gen.DomainResourceGroupFailure {
	out := make([]gen.DomainResourceGroupFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, gen.DomainResourceGroupFailure{
			DomainId: f.ID.ScopeID.UUID(), ResourceGroupId: f.ID.ResourceGroupID.UUID(), Message: resourcegroupapi.FailureMessage(f.Err),
		})
	}
	return out
}

func adminDomainFilter(f gen.AdminDomainResourceGroupFilter) resourcegroup.RelationFilter[entity.DomainKind] {
	out := resourcegroup.RelationFilter[entity.DomainKind]{
		ScopeID:         restfilter.UUID((*restfilter.UUIDInput)(f.DomainId)),
		ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
	}
	out.And, out.Or, out.Not = nestedDomainFilters(f.AND), nestedDomainFilters(f.OR), nestedDomainFilters(f.NOT)
	return out
}

// nestedDomainFilters converts the list of a nested filter; a nil list is nil.
func nestedDomainFilters(list *[]gen.AdminDomainResourceGroupFilter) []resourcegroup.RelationFilter[entity.DomainKind] {
	if list == nil {
		return nil
	}
	out := make([]resourcegroup.RelationFilter[entity.DomainKind], len(*list))
	for i, f := range *list {
		out[i] = adminDomainFilter(f)
	}
	return out
}

// LinkProjectResourceGroup relates one project and one resource group.
func (h *Handler) LinkProjectResourceGroup(ctx context.Context, req gen.LinkProjectResourceGroupRequestObject) (gen.LinkProjectResourceGroupResponseObject, error) {
	r, err := h.projects.Link(ctx, projectRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkProjectResourceGroup200JSONResponse(projectResponse(r)), nil
}

// UnlinkProjectResourceGroup unrelates one project and one resource group.
func (h *Handler) UnlinkProjectResourceGroup(ctx context.Context, req gen.UnlinkProjectResourceGroupRequestObject) (gen.UnlinkProjectResourceGroupResponseObject, error) {
	r, err := h.projects.Unlink(ctx, projectRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkProjectResourceGroup200JSONResponse(gen.UnlinkedProjectResourceGroup(projectResponse(r))), nil
}

// PartialBulkLinkProjectResourceGroup relates each project and resource group pair.
func (h *Handler) PartialBulkLinkProjectResourceGroup(ctx context.Context, req gen.PartialBulkLinkProjectResourceGroupRequestObject) (gen.PartialBulkLinkProjectResourceGroupResponseObject, error) {
	res, err := h.projects.PartialBulkLink(ctx, projectRelations(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkLinkProjectResourceGroupPayload{
		Successes: make([]gen.ProjectResourceGroup, 0, len(res.Successes)),
		Failed:    projectFailures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, projectResponse(r))
	}
	return gen.PartialBulkLinkProjectResourceGroup200JSONResponse(out), nil
}

// PartialBulkUnlinkProjectResourceGroup unrelates each project and resource group pair.
func (h *Handler) PartialBulkUnlinkProjectResourceGroup(ctx context.Context, req gen.PartialBulkUnlinkProjectResourceGroupRequestObject) (gen.PartialBulkUnlinkProjectResourceGroupResponseObject, error) {
	res, err := h.projects.PartialBulkUnlink(ctx, projectRelations(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkUnlinkProjectResourceGroupPayload{
		Successes: make([]gen.UnlinkedProjectResourceGroup, 0, len(res.Successes)),
		Failed:    projectFailures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, gen.UnlinkedProjectResourceGroup(projectResponse(r)))
	}
	return gen.PartialBulkUnlinkProjectResourceGroup200JSONResponse(out), nil
}

// AdminSearchProjectResourceGroups reads one page of the relations of every project.
func (h *Handler) AdminSearchProjectResourceGroups(ctx context.Context, req gen.AdminSearchProjectResourceGroupsRequestObject) (gen.AdminSearchProjectResourceGroupsResponseObject, error) {
	var in resourcegroup.RelationSearchInput[entity.ProjectKind]
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = adminProjectFilter(*b.Filter)
		}
	}
	res, err := h.projects.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ProjectResourceGroupPage{Items: make([]gen.ProjectResourceGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, projectResponse(r))
	}
	return gen.AdminSearchProjectResourceGroups200JSONResponse(out), nil
}

func projectResponse(r resourcegroup.Relation[entity.ProjectKind]) gen.ProjectResourceGroup {
	return gen.ProjectResourceGroup{ProjectId: r.ScopeID.UUID(), ResourceGroupId: r.ResourceGroupID.UUID()}
}

func projectRelation(it gen.ProjectResourceGroupPairInput) resourcegroup.Relation[entity.ProjectKind] {
	return resourcegroup.Relation[entity.ProjectKind]{ScopeID: entity.NewID[entity.ProjectKind](it.ProjectId), ResourceGroupID: groupID(it.ResourceGroupId)}
}

func projectRelations(items []gen.ProjectResourceGroupPairInput) []resourcegroup.Relation[entity.ProjectKind] {
	out := make([]resourcegroup.Relation[entity.ProjectKind], len(items))
	for i, it := range items {
		out[i] = projectRelation(it)
	}
	return out
}

func projectFailures(failed []query.Failure[resourcegroup.Relation[entity.ProjectKind]]) []gen.ProjectResourceGroupFailure {
	out := make([]gen.ProjectResourceGroupFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, gen.ProjectResourceGroupFailure{
			ProjectId: f.ID.ScopeID.UUID(), ResourceGroupId: f.ID.ResourceGroupID.UUID(), Message: resourcegroupapi.FailureMessage(f.Err),
		})
	}
	return out
}

func adminProjectFilter(f gen.AdminProjectResourceGroupFilter) resourcegroup.RelationFilter[entity.ProjectKind] {
	out := resourcegroup.RelationFilter[entity.ProjectKind]{
		ScopeID:         restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId)),
		ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
	}
	out.And, out.Or, out.Not = nestedProjectFilters(f.AND), nestedProjectFilters(f.OR), nestedProjectFilters(f.NOT)
	return out
}

// nestedProjectFilters converts the list of a nested filter; a nil list is nil.
func nestedProjectFilters(list *[]gen.AdminProjectResourceGroupFilter) []resourcegroup.RelationFilter[entity.ProjectKind] {
	if list == nil {
		return nil
	}
	out := make([]resourcegroup.RelationFilter[entity.ProjectKind], len(*list))
	for i, f := range *list {
		out[i] = adminProjectFilter(f)
	}
	return out
}

// LinkUserResourceGroup relates one user and one resource group.
func (h *Handler) LinkUserResourceGroup(ctx context.Context, req gen.LinkUserResourceGroupRequestObject) (gen.LinkUserResourceGroupResponseObject, error) {
	r, err := h.users.Link(ctx, userRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkUserResourceGroup200JSONResponse(userResponse(r)), nil
}

// UnlinkUserResourceGroup unrelates one user and one resource group.
func (h *Handler) UnlinkUserResourceGroup(ctx context.Context, req gen.UnlinkUserResourceGroupRequestObject) (gen.UnlinkUserResourceGroupResponseObject, error) {
	r, err := h.users.Unlink(ctx, userRelation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkUserResourceGroup200JSONResponse(gen.UnlinkedUserResourceGroup(userResponse(r))), nil
}

// PartialBulkLinkUserResourceGroup relates each user and resource group pair.
func (h *Handler) PartialBulkLinkUserResourceGroup(ctx context.Context, req gen.PartialBulkLinkUserResourceGroupRequestObject) (gen.PartialBulkLinkUserResourceGroupResponseObject, error) {
	res, err := h.users.PartialBulkLink(ctx, userRelations(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkLinkUserResourceGroupPayload{
		Successes: make([]gen.UserResourceGroup, 0, len(res.Successes)),
		Failed:    userFailures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, userResponse(r))
	}
	return gen.PartialBulkLinkUserResourceGroup200JSONResponse(out), nil
}

// PartialBulkUnlinkUserResourceGroup unrelates each user and resource group pair.
func (h *Handler) PartialBulkUnlinkUserResourceGroup(ctx context.Context, req gen.PartialBulkUnlinkUserResourceGroupRequestObject) (gen.PartialBulkUnlinkUserResourceGroupResponseObject, error) {
	res, err := h.users.PartialBulkUnlink(ctx, userRelations(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkUnlinkUserResourceGroupPayload{
		Successes: make([]gen.UnlinkedUserResourceGroup, 0, len(res.Successes)),
		Failed:    userFailures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, gen.UnlinkedUserResourceGroup(userResponse(r)))
	}
	return gen.PartialBulkUnlinkUserResourceGroup200JSONResponse(out), nil
}

// AdminSearchUserResourceGroups reads one page of the relations of every user.
func (h *Handler) AdminSearchUserResourceGroups(ctx context.Context, req gen.AdminSearchUserResourceGroupsRequestObject) (gen.AdminSearchUserResourceGroupsResponseObject, error) {
	var in resourcegroup.RelationSearchInput[entity.UserKind]
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = adminUserFilter(*b.Filter)
		}
	}
	res, err := h.users.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.UserResourceGroupPage{Items: make([]gen.UserResourceGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, userResponse(r))
	}
	return gen.AdminSearchUserResourceGroups200JSONResponse(out), nil
}

func userResponse(r resourcegroup.Relation[entity.UserKind]) gen.UserResourceGroup {
	return gen.UserResourceGroup{UserId: r.ScopeID.UUID(), ResourceGroupId: r.ResourceGroupID.UUID()}
}

func userRelation(it gen.UserResourceGroupPairInput) resourcegroup.Relation[entity.UserKind] {
	return resourcegroup.Relation[entity.UserKind]{ScopeID: entity.NewID[entity.UserKind](it.UserId), ResourceGroupID: groupID(it.ResourceGroupId)}
}

func userRelations(items []gen.UserResourceGroupPairInput) []resourcegroup.Relation[entity.UserKind] {
	out := make([]resourcegroup.Relation[entity.UserKind], len(items))
	for i, it := range items {
		out[i] = userRelation(it)
	}
	return out
}

func userFailures(failed []query.Failure[resourcegroup.Relation[entity.UserKind]]) []gen.UserResourceGroupFailure {
	out := make([]gen.UserResourceGroupFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, gen.UserResourceGroupFailure{
			UserId: f.ID.ScopeID.UUID(), ResourceGroupId: f.ID.ResourceGroupID.UUID(), Message: resourcegroupapi.FailureMessage(f.Err),
		})
	}
	return out
}

func adminUserFilter(f gen.AdminUserResourceGroupFilter) resourcegroup.RelationFilter[entity.UserKind] {
	out := resourcegroup.RelationFilter[entity.UserKind]{
		ScopeID:         restfilter.UUID((*restfilter.UUIDInput)(f.UserId)),
		ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
	}
	out.And, out.Or, out.Not = nestedUserFilters(f.AND), nestedUserFilters(f.OR), nestedUserFilters(f.NOT)
	return out
}

// nestedUserFilters converts the list of a nested filter; a nil list is nil.
func nestedUserFilters(list *[]gen.AdminUserResourceGroupFilter) []resourcegroup.RelationFilter[entity.UserKind] {
	if list == nil {
		return nil
	}
	out := make([]resourcegroup.RelationFilter[entity.UserKind], len(*list))
	for i, f := range *list {
		out[i] = adminUserFilter(f)
	}
	return out
}
