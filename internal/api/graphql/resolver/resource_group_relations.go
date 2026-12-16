package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// domainResourceGroupTypeName is the GraphQL type name of the relation of a domain and a resource group.
const domainResourceGroupTypeName = "DomainResourceGroup"

func domainResourceGroupNode(rel resourcegroup.Relation[entity.DomainKind]) *gen.DomainResourceGroup {
	return &gen.DomainResourceGroup{ID: domainResourceGroupPairID(rel), DomainID: rel.ScopeID.UUID(), ResourceGroupID: rel.ResourceGroupID.UUID()}
}

func domainResourceGroupPairID(rel resourcegroup.Relation[entity.DomainKind]) string {
	return compat.EncodePairID(domainResourceGroupTypeName, rel.ScopeID.UUID(), rel.ResourceGroupID.UUID())
}

func domainResourceGroupRelations(items []*gen.DomainResourceGroupPairInput) []resourcegroup.Relation[entity.DomainKind] {
	out := make([]resourcegroup.Relation[entity.DomainKind], len(items))
	for i, it := range items {
		out[i] = resourcegroup.Relation[entity.DomainKind]{ScopeID: entity.NewID[entity.DomainKind](it.DomainID), ResourceGroupID: resourceGroupID(it.ResourceGroupID)}
	}
	return out
}

func domainResourceGroupFailures(failed []query.Failure[resourcegroup.Relation[entity.DomainKind]]) []*gen.DomainResourceGroupFailure {
	out := make([]*gen.DomainResourceGroupFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, &gen.DomainResourceGroupFailure{
			DomainID: f.ID.ScopeID.UUID(), ResourceGroupID: f.ID.ResourceGroupID.UUID(), Message: resourcegroupapi.FailureMessage(f.Err),
		})
	}
	return out
}

func (r *Resolver) domainResourceGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	pair := func(k nodeKey) resourcegroup.Relation[entity.DomainKind] {
		return resourcegroup.Relation[entity.DomainKind]{ScopeID: entity.NewID[entity.DomainKind](k.First), ResourceGroupID: resourceGroupID(k.Second)}
	}
	var want []resourcegroup.Relation[entity.DomainKind]
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, pair(k))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ResourceGroupDomains.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[resourcegroup.Relation[entity.DomainKind]]*gen.DomainResourceGroup, len(res.Successes))
	for _, rel := range res.Successes {
		found[rel] = domainResourceGroupNode(rel)
	}
	for i, k := range keys {
		if k.isRow() {
			continue
		}
		if n, ok := found[pair(k)]; ok {
			out[i] = n
		}
	}
	return out, nil
}

func domainResourceGroupPage(res query.Result[resourcegroup.Relation[entity.DomainKind]]) *gen.DomainResourceGroupPage {
	out := &gen.DomainResourceGroupPage{Items: make([]*gen.DomainResourceGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, rel := range res.Items {
		out.Items = append(out.Items, domainResourceGroupNode(rel))
	}
	return out
}

func domainResourceGroupFilter(f gen.DomainResourceGroupFilter) resourcegroup.RelationFilter[entity.DomainKind] {
	return resourcegroup.RelationFilter[entity.DomainKind]{ScopeID: uuidFilter(f.DomainID), ResourceGroupID: uuidFilter(f.ResourceGroupID)}
}

func adminDomainResourceGroupFilter(f gen.AdminDomainResourceGroupFilter) resourcegroup.RelationFilter[entity.DomainKind] {
	out := domainResourceGroupFilter(gen.DomainResourceGroupFilter{DomainID: f.DomainID, ResourceGroupID: f.ResourceGroupID})
	out.And, out.Or, out.Not = nestedAdminDomainResourceGroupFilters(f.And), nestedAdminDomainResourceGroupFilters(f.Or), nestedAdminDomainResourceGroupFilters(f.Not)
	return out
}

func nestedAdminDomainResourceGroupFilters(list []*gen.AdminDomainResourceGroupFilter) []resourcegroup.RelationFilter[entity.DomainKind] {
	if list == nil {
		return nil
	}
	out := make([]resourcegroup.RelationFilter[entity.DomainKind], len(list))
	for i, f := range list {
		out[i] = adminDomainResourceGroupFilter(*f)
	}
	return out
}

// domainResourceGroupList reads the page of the relations under one resource group.
func (r *Resolver) domainResourceGroupList(ctx context.Context, group uuid.UUID, filter *gen.DomainResourceGroupFilter, limit, offset *int) (*gen.DomainResourceGroupPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.RelationListInput[entity.DomainKind]{ResourceGroups: []entity.ResourceGroupID{resourceGroupID(group)}, Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = domainResourceGroupFilter(*filter)
	}
	res, err := r.ResourceGroupDomains.List(ctx, in)
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	return domainResourceGroupPage(res.Successes[0].Page), nil
}

func (r *Resolver) domainResourceGroupSearch(ctx context.Context, filter *gen.AdminDomainResourceGroupFilter, limit, offset *int) (*gen.DomainResourceGroupPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.RelationSearchInput[entity.DomainKind]{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = adminDomainResourceGroupFilter(*filter)
	}
	res, err := r.ResourceGroupDomains.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return domainResourceGroupPage(res), nil
}

func (r *Resolver) linkDomainResourceGroup(ctx context.Context, input gen.DomainResourceGroupPairInput) (*gen.DomainResourceGroup, error) {
	rel, err := r.ResourceGroupDomains.Link(ctx, domainResourceGroupRelations([]*gen.DomainResourceGroupPairInput{&input})[0])
	if err != nil {
		return nil, err
	}
	return domainResourceGroupNode(rel), nil
}

func (r *Resolver) unlinkDomainResourceGroup(ctx context.Context, input gen.DomainResourceGroupPairInput) (*gen.UnlinkedDomainResourceGroup, error) {
	rel, err := r.ResourceGroupDomains.Unlink(ctx, domainResourceGroupRelations([]*gen.DomainResourceGroupPairInput{&input})[0])
	if err != nil {
		return nil, err
	}
	return &gen.UnlinkedDomainResourceGroup{PurgedID: domainResourceGroupPairID(rel), DomainID: rel.ScopeID.UUID(), ResourceGroupID: rel.ResourceGroupID.UUID()}, nil
}

func (r *Resolver) partialBulkLinkDomainResourceGroup(ctx context.Context, input gen.PartialBulkLinkDomainResourceGroupInput) (*gen.PartialBulkLinkDomainResourceGroupPayload, error) {
	res, err := r.ResourceGroupDomains.PartialBulkLink(ctx, domainResourceGroupRelations(input.Items))
	if err != nil {
		return nil, err
	}
	out := &gen.PartialBulkLinkDomainResourceGroupPayload{
		Successes: make([]*gen.DomainResourceGroup, 0, len(res.Successes)),
		Failed:    domainResourceGroupFailures(res.Failed),
	}
	for _, rel := range res.Successes {
		out.Successes = append(out.Successes, domainResourceGroupNode(rel))
	}
	return out, nil
}

func (r *Resolver) partialBulkUnlinkDomainResourceGroup(ctx context.Context, input gen.PartialBulkUnlinkDomainResourceGroupInput) (*gen.PartialBulkUnlinkDomainResourceGroupPayload, error) {
	res, err := r.ResourceGroupDomains.PartialBulkUnlink(ctx, domainResourceGroupRelations(input.Items))
	if err != nil {
		return nil, err
	}
	out := &gen.PartialBulkUnlinkDomainResourceGroupPayload{
		Successes: make([]*gen.UnlinkedDomainResourceGroup, 0, len(res.Successes)),
		Failed:    domainResourceGroupFailures(res.Failed),
	}
	for _, rel := range res.Successes {
		out.Successes = append(out.Successes, &gen.UnlinkedDomainResourceGroup{PurgedID: domainResourceGroupPairID(rel), DomainID: rel.ScopeID.UUID(), ResourceGroupID: rel.ResourceGroupID.UUID()})
	}
	return out, nil
}

func (r *Resolver) replaceDomainResourceGroupAssignments(ctx context.Context, scope uuid.UUID, input gen.ReplaceResourceGroupAssignmentsInput) ([]*gen.DomainResourceGroupAssignment, error) {
	res, err := r.DomainAssignments.Replace(ctx, resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{
		ScopeID: entity.NewID[entity.DomainKind](scope), Items: assignmentItems(input.Items),
	})
	if err != nil {
		return nil, err
	}
	out := make([]*gen.DomainResourceGroupAssignment, len(res))
	for i, a := range res {
		out[i] = &gen.DomainResourceGroupAssignment{
			DomainID: a.ScopeID.UUID(), ResourceGroupID: a.ResourceGroupID.UUID(), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
		if a.ResourcePolicyID != nil {
			id := a.ResourcePolicyID.UUID()
			out[i].ResourcePolicyID = &id
		}
		if a.SessionProfileID != nil {
			id := a.SessionProfileID.UUID()
			out[i].SessionProfileID = &id
		}
	}
	return out, nil
}

// projectResourceGroupTypeName is the GraphQL type name of the relation of a project and a resource group.
const projectResourceGroupTypeName = "ProjectResourceGroup"

func projectResourceGroupNode(rel resourcegroup.Relation[entity.ProjectKind]) *gen.ProjectResourceGroup {
	return &gen.ProjectResourceGroup{ID: projectResourceGroupPairID(rel), ProjectID: rel.ScopeID.UUID(), ResourceGroupID: rel.ResourceGroupID.UUID()}
}

func projectResourceGroupPairID(rel resourcegroup.Relation[entity.ProjectKind]) string {
	return compat.EncodePairID(projectResourceGroupTypeName, rel.ScopeID.UUID(), rel.ResourceGroupID.UUID())
}

func projectResourceGroupRelations(items []*gen.ProjectResourceGroupPairInput) []resourcegroup.Relation[entity.ProjectKind] {
	out := make([]resourcegroup.Relation[entity.ProjectKind], len(items))
	for i, it := range items {
		out[i] = resourcegroup.Relation[entity.ProjectKind]{ScopeID: entity.NewID[entity.ProjectKind](it.ProjectID), ResourceGroupID: resourceGroupID(it.ResourceGroupID)}
	}
	return out
}

func projectResourceGroupFailures(failed []query.Failure[resourcegroup.Relation[entity.ProjectKind]]) []*gen.ProjectResourceGroupFailure {
	out := make([]*gen.ProjectResourceGroupFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, &gen.ProjectResourceGroupFailure{
			ProjectID: f.ID.ScopeID.UUID(), ResourceGroupID: f.ID.ResourceGroupID.UUID(), Message: resourcegroupapi.FailureMessage(f.Err),
		})
	}
	return out
}

func (r *Resolver) projectResourceGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	pair := func(k nodeKey) resourcegroup.Relation[entity.ProjectKind] {
		return resourcegroup.Relation[entity.ProjectKind]{ScopeID: entity.NewID[entity.ProjectKind](k.First), ResourceGroupID: resourceGroupID(k.Second)}
	}
	var want []resourcegroup.Relation[entity.ProjectKind]
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, pair(k))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ResourceGroupProjects.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[resourcegroup.Relation[entity.ProjectKind]]*gen.ProjectResourceGroup, len(res.Successes))
	for _, rel := range res.Successes {
		found[rel] = projectResourceGroupNode(rel)
	}
	for i, k := range keys {
		if k.isRow() {
			continue
		}
		if n, ok := found[pair(k)]; ok {
			out[i] = n
		}
	}
	return out, nil
}

func projectResourceGroupPage(res query.Result[resourcegroup.Relation[entity.ProjectKind]]) *gen.ProjectResourceGroupPage {
	out := &gen.ProjectResourceGroupPage{Items: make([]*gen.ProjectResourceGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, rel := range res.Items {
		out.Items = append(out.Items, projectResourceGroupNode(rel))
	}
	return out
}

func projectResourceGroupFilter(f gen.ProjectResourceGroupFilter) resourcegroup.RelationFilter[entity.ProjectKind] {
	return resourcegroup.RelationFilter[entity.ProjectKind]{ScopeID: uuidFilter(f.ProjectID), ResourceGroupID: uuidFilter(f.ResourceGroupID)}
}

func adminProjectResourceGroupFilter(f gen.AdminProjectResourceGroupFilter) resourcegroup.RelationFilter[entity.ProjectKind] {
	out := projectResourceGroupFilter(gen.ProjectResourceGroupFilter{ProjectID: f.ProjectID, ResourceGroupID: f.ResourceGroupID})
	out.And, out.Or, out.Not = nestedAdminProjectResourceGroupFilters(f.And), nestedAdminProjectResourceGroupFilters(f.Or), nestedAdminProjectResourceGroupFilters(f.Not)
	return out
}

func nestedAdminProjectResourceGroupFilters(list []*gen.AdminProjectResourceGroupFilter) []resourcegroup.RelationFilter[entity.ProjectKind] {
	if list == nil {
		return nil
	}
	out := make([]resourcegroup.RelationFilter[entity.ProjectKind], len(list))
	for i, f := range list {
		out[i] = adminProjectResourceGroupFilter(*f)
	}
	return out
}

// projectResourceGroupList reads the page of the relations under one resource group.
func (r *Resolver) projectResourceGroupList(ctx context.Context, group uuid.UUID, filter *gen.ProjectResourceGroupFilter, limit, offset *int) (*gen.ProjectResourceGroupPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.RelationListInput[entity.ProjectKind]{ResourceGroups: []entity.ResourceGroupID{resourceGroupID(group)}, Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = projectResourceGroupFilter(*filter)
	}
	res, err := r.ResourceGroupProjects.List(ctx, in)
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	return projectResourceGroupPage(res.Successes[0].Page), nil
}

func (r *Resolver) projectResourceGroupSearch(ctx context.Context, filter *gen.AdminProjectResourceGroupFilter, limit, offset *int) (*gen.ProjectResourceGroupPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.RelationSearchInput[entity.ProjectKind]{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = adminProjectResourceGroupFilter(*filter)
	}
	res, err := r.ResourceGroupProjects.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return projectResourceGroupPage(res), nil
}

func (r *Resolver) linkProjectResourceGroup(ctx context.Context, input gen.ProjectResourceGroupPairInput) (*gen.ProjectResourceGroup, error) {
	rel, err := r.ResourceGroupProjects.Link(ctx, projectResourceGroupRelations([]*gen.ProjectResourceGroupPairInput{&input})[0])
	if err != nil {
		return nil, err
	}
	return projectResourceGroupNode(rel), nil
}

func (r *Resolver) unlinkProjectResourceGroup(ctx context.Context, input gen.ProjectResourceGroupPairInput) (*gen.UnlinkedProjectResourceGroup, error) {
	rel, err := r.ResourceGroupProjects.Unlink(ctx, projectResourceGroupRelations([]*gen.ProjectResourceGroupPairInput{&input})[0])
	if err != nil {
		return nil, err
	}
	return &gen.UnlinkedProjectResourceGroup{PurgedID: projectResourceGroupPairID(rel), ProjectID: rel.ScopeID.UUID(), ResourceGroupID: rel.ResourceGroupID.UUID()}, nil
}

func (r *Resolver) partialBulkLinkProjectResourceGroup(ctx context.Context, input gen.PartialBulkLinkProjectResourceGroupInput) (*gen.PartialBulkLinkProjectResourceGroupPayload, error) {
	res, err := r.ResourceGroupProjects.PartialBulkLink(ctx, projectResourceGroupRelations(input.Items))
	if err != nil {
		return nil, err
	}
	out := &gen.PartialBulkLinkProjectResourceGroupPayload{
		Successes: make([]*gen.ProjectResourceGroup, 0, len(res.Successes)),
		Failed:    projectResourceGroupFailures(res.Failed),
	}
	for _, rel := range res.Successes {
		out.Successes = append(out.Successes, projectResourceGroupNode(rel))
	}
	return out, nil
}

func (r *Resolver) partialBulkUnlinkProjectResourceGroup(ctx context.Context, input gen.PartialBulkUnlinkProjectResourceGroupInput) (*gen.PartialBulkUnlinkProjectResourceGroupPayload, error) {
	res, err := r.ResourceGroupProjects.PartialBulkUnlink(ctx, projectResourceGroupRelations(input.Items))
	if err != nil {
		return nil, err
	}
	out := &gen.PartialBulkUnlinkProjectResourceGroupPayload{
		Successes: make([]*gen.UnlinkedProjectResourceGroup, 0, len(res.Successes)),
		Failed:    projectResourceGroupFailures(res.Failed),
	}
	for _, rel := range res.Successes {
		out.Successes = append(out.Successes, &gen.UnlinkedProjectResourceGroup{PurgedID: projectResourceGroupPairID(rel), ProjectID: rel.ScopeID.UUID(), ResourceGroupID: rel.ResourceGroupID.UUID()})
	}
	return out, nil
}

func (r *Resolver) replaceProjectResourceGroupAssignments(ctx context.Context, scope uuid.UUID, input gen.ReplaceResourceGroupAssignmentsInput) ([]*gen.ProjectResourceGroupAssignment, error) {
	res, err := r.ProjectAssignments.Replace(ctx, resourcegroup.ReplaceAssignmentsInput[entity.ProjectKind]{
		ScopeID: entity.NewID[entity.ProjectKind](scope), Items: assignmentItems(input.Items),
	})
	if err != nil {
		return nil, err
	}
	out := make([]*gen.ProjectResourceGroupAssignment, len(res))
	for i, a := range res {
		out[i] = &gen.ProjectResourceGroupAssignment{
			ProjectID: a.ScopeID.UUID(), ResourceGroupID: a.ResourceGroupID.UUID(), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
		if a.ResourcePolicyID != nil {
			id := a.ResourcePolicyID.UUID()
			out[i].ResourcePolicyID = &id
		}
		if a.SessionProfileID != nil {
			id := a.SessionProfileID.UUID()
			out[i].SessionProfileID = &id
		}
	}
	return out, nil
}

// userResourceGroupTypeName is the GraphQL type name of the relation of a user and a resource group.
const userResourceGroupTypeName = "UserResourceGroup"

func userResourceGroupNode(rel resourcegroup.Relation[entity.UserKind]) *gen.UserResourceGroup {
	return &gen.UserResourceGroup{ID: userResourceGroupPairID(rel), UserID: rel.ScopeID.UUID(), ResourceGroupID: rel.ResourceGroupID.UUID()}
}

func userResourceGroupPairID(rel resourcegroup.Relation[entity.UserKind]) string {
	return compat.EncodePairID(userResourceGroupTypeName, rel.ScopeID.UUID(), rel.ResourceGroupID.UUID())
}

func userResourceGroupRelations(items []*gen.UserResourceGroupPairInput) []resourcegroup.Relation[entity.UserKind] {
	out := make([]resourcegroup.Relation[entity.UserKind], len(items))
	for i, it := range items {
		out[i] = resourcegroup.Relation[entity.UserKind]{ScopeID: entity.NewID[entity.UserKind](it.UserID), ResourceGroupID: resourceGroupID(it.ResourceGroupID)}
	}
	return out
}

func userResourceGroupFailures(failed []query.Failure[resourcegroup.Relation[entity.UserKind]]) []*gen.UserResourceGroupFailure {
	out := make([]*gen.UserResourceGroupFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, &gen.UserResourceGroupFailure{
			UserID: f.ID.ScopeID.UUID(), ResourceGroupID: f.ID.ResourceGroupID.UUID(), Message: resourcegroupapi.FailureMessage(f.Err),
		})
	}
	return out
}

func (r *Resolver) userResourceGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	pair := func(k nodeKey) resourcegroup.Relation[entity.UserKind] {
		return resourcegroup.Relation[entity.UserKind]{ScopeID: entity.NewID[entity.UserKind](k.First), ResourceGroupID: resourceGroupID(k.Second)}
	}
	var want []resourcegroup.Relation[entity.UserKind]
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, pair(k))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ResourceGroupUsers.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[resourcegroup.Relation[entity.UserKind]]*gen.UserResourceGroup, len(res.Successes))
	for _, rel := range res.Successes {
		found[rel] = userResourceGroupNode(rel)
	}
	for i, k := range keys {
		if k.isRow() {
			continue
		}
		if n, ok := found[pair(k)]; ok {
			out[i] = n
		}
	}
	return out, nil
}

func userResourceGroupPage(res query.Result[resourcegroup.Relation[entity.UserKind]]) *gen.UserResourceGroupPage {
	out := &gen.UserResourceGroupPage{Items: make([]*gen.UserResourceGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, rel := range res.Items {
		out.Items = append(out.Items, userResourceGroupNode(rel))
	}
	return out
}

func userResourceGroupFilter(f gen.UserResourceGroupFilter) resourcegroup.RelationFilter[entity.UserKind] {
	return resourcegroup.RelationFilter[entity.UserKind]{ScopeID: uuidFilter(f.UserID), ResourceGroupID: uuidFilter(f.ResourceGroupID)}
}

func adminUserResourceGroupFilter(f gen.AdminUserResourceGroupFilter) resourcegroup.RelationFilter[entity.UserKind] {
	out := userResourceGroupFilter(gen.UserResourceGroupFilter{UserID: f.UserID, ResourceGroupID: f.ResourceGroupID})
	out.And, out.Or, out.Not = nestedAdminUserResourceGroupFilters(f.And), nestedAdminUserResourceGroupFilters(f.Or), nestedAdminUserResourceGroupFilters(f.Not)
	return out
}

func nestedAdminUserResourceGroupFilters(list []*gen.AdminUserResourceGroupFilter) []resourcegroup.RelationFilter[entity.UserKind] {
	if list == nil {
		return nil
	}
	out := make([]resourcegroup.RelationFilter[entity.UserKind], len(list))
	for i, f := range list {
		out[i] = adminUserResourceGroupFilter(*f)
	}
	return out
}

// userResourceGroupList reads the page of the relations under one resource group.
func (r *Resolver) userResourceGroupList(ctx context.Context, group uuid.UUID, filter *gen.UserResourceGroupFilter, limit, offset *int) (*gen.UserResourceGroupPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.RelationListInput[entity.UserKind]{ResourceGroups: []entity.ResourceGroupID{resourceGroupID(group)}, Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = userResourceGroupFilter(*filter)
	}
	res, err := r.ResourceGroupUsers.List(ctx, in)
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	return userResourceGroupPage(res.Successes[0].Page), nil
}

func (r *Resolver) userResourceGroupSearch(ctx context.Context, filter *gen.AdminUserResourceGroupFilter, limit, offset *int) (*gen.UserResourceGroupPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.RelationSearchInput[entity.UserKind]{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = adminUserResourceGroupFilter(*filter)
	}
	res, err := r.ResourceGroupUsers.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return userResourceGroupPage(res), nil
}

func (r *Resolver) linkUserResourceGroup(ctx context.Context, input gen.UserResourceGroupPairInput) (*gen.UserResourceGroup, error) {
	rel, err := r.ResourceGroupUsers.Link(ctx, userResourceGroupRelations([]*gen.UserResourceGroupPairInput{&input})[0])
	if err != nil {
		return nil, err
	}
	return userResourceGroupNode(rel), nil
}

func (r *Resolver) unlinkUserResourceGroup(ctx context.Context, input gen.UserResourceGroupPairInput) (*gen.UnlinkedUserResourceGroup, error) {
	rel, err := r.ResourceGroupUsers.Unlink(ctx, userResourceGroupRelations([]*gen.UserResourceGroupPairInput{&input})[0])
	if err != nil {
		return nil, err
	}
	return &gen.UnlinkedUserResourceGroup{PurgedID: userResourceGroupPairID(rel), UserID: rel.ScopeID.UUID(), ResourceGroupID: rel.ResourceGroupID.UUID()}, nil
}

func (r *Resolver) partialBulkLinkUserResourceGroup(ctx context.Context, input gen.PartialBulkLinkUserResourceGroupInput) (*gen.PartialBulkLinkUserResourceGroupPayload, error) {
	res, err := r.ResourceGroupUsers.PartialBulkLink(ctx, userResourceGroupRelations(input.Items))
	if err != nil {
		return nil, err
	}
	out := &gen.PartialBulkLinkUserResourceGroupPayload{
		Successes: make([]*gen.UserResourceGroup, 0, len(res.Successes)),
		Failed:    userResourceGroupFailures(res.Failed),
	}
	for _, rel := range res.Successes {
		out.Successes = append(out.Successes, userResourceGroupNode(rel))
	}
	return out, nil
}

func (r *Resolver) partialBulkUnlinkUserResourceGroup(ctx context.Context, input gen.PartialBulkUnlinkUserResourceGroupInput) (*gen.PartialBulkUnlinkUserResourceGroupPayload, error) {
	res, err := r.ResourceGroupUsers.PartialBulkUnlink(ctx, userResourceGroupRelations(input.Items))
	if err != nil {
		return nil, err
	}
	out := &gen.PartialBulkUnlinkUserResourceGroupPayload{
		Successes: make([]*gen.UnlinkedUserResourceGroup, 0, len(res.Successes)),
		Failed:    userResourceGroupFailures(res.Failed),
	}
	for _, rel := range res.Successes {
		out.Successes = append(out.Successes, &gen.UnlinkedUserResourceGroup{PurgedID: userResourceGroupPairID(rel), UserID: rel.ScopeID.UUID(), ResourceGroupID: rel.ResourceGroupID.UUID()})
	}
	return out, nil
}

func (r *Resolver) replaceUserResourceGroupAssignments(ctx context.Context, scope uuid.UUID, input gen.ReplaceResourceGroupAssignmentsInput) ([]*gen.UserResourceGroupAssignment, error) {
	res, err := r.UserAssignments.Replace(ctx, resourcegroup.ReplaceAssignmentsInput[entity.UserKind]{
		ScopeID: entity.NewID[entity.UserKind](scope), Items: assignmentItems(input.Items),
	})
	if err != nil {
		return nil, err
	}
	out := make([]*gen.UserResourceGroupAssignment, len(res))
	for i, a := range res {
		out[i] = &gen.UserResourceGroupAssignment{
			UserID: a.ScopeID.UUID(), ResourceGroupID: a.ResourceGroupID.UUID(), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
		if a.ResourcePolicyID != nil {
			id := a.ResourcePolicyID.UUID()
			out[i].ResourcePolicyID = &id
		}
		if a.SessionProfileID != nil {
			id := a.SessionProfileID.UUID()
			out[i].SessionProfileID = &id
		}
	}
	return out, nil
}

func assignmentItems(in []*gen.ResourceGroupAssignmentInput) []resourcegroup.AssignmentItem {
	out := make([]resourcegroup.AssignmentItem, len(in))
	for i, it := range in {
		out[i] = resourcegroup.AssignmentItem{ResourceGroupID: resourceGroupID(it.ResourceGroupID)}
		if it.ResourcePolicyID != nil {
			id := entity.NewID[entity.ResourcePolicyKind](*it.ResourcePolicyID)
			out[i].ResourcePolicyID = &id
		}
		if it.SessionProfileID != nil {
			id := entity.NewID[entity.SessionProfileKind](*it.SessionProfileID)
			out[i].SessionProfileID = &id
		}
	}
	return out
}

// resourceGroupAssignment reads the resource group of an assignment.
func (r *Resolver) resourceGroupAssignment(ctx context.Context, id uuid.UUID) (*gen.ResourceGroup, error) {
	rg, err := r.ResourceGroups.Get(ctx, resourceGroupID(id))
	if err != nil {
		return nil, err
	}
	return r.resourceGroupOne(ctx, rg, false)
}

// resourceGroupStorageVolumeTypeName is the GraphQL type name of the relation of a resource
// group and a storage volume.
const resourceGroupStorageVolumeTypeName = "ResourceGroupStorageVolume"

func storageVolumeNode(rel resourcegroup.StorageVolumeRelation) *gen.ResourceGroupStorageVolume {
	return &gen.ResourceGroupStorageVolume{
		ID:              compat.EncodePairID(resourceGroupStorageVolumeTypeName, rel.ResourceGroupID.UUID(), rel.StorageVolumeID.UUID()),
		ResourceGroupID: rel.ResourceGroupID.UUID(), StorageVolumeID: rel.StorageVolumeID.UUID(), IsDefault: rel.IsDefault, Enabled: rel.Enabled,
	}
}

func storageVolumePair(group, volume uuid.UUID) resourcegroup.StorageVolumePair {
	return resourcegroup.StorageVolumePair{ResourceGroupID: resourceGroupID(group), StorageVolumeID: entity.NewID[entity.StorageVolumeKind](volume)}
}

func (r *Resolver) storageVolumeNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []resourcegroup.StorageVolumePair
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, storageVolumePair(k.First, k.Second))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ResourceGroupStorageVolumes.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[resourcegroup.StorageVolumePair]*gen.ResourceGroupStorageVolume, len(res.Successes))
	for _, rel := range res.Successes {
		found[rel.StorageVolumePair] = storageVolumeNode(rel)
	}
	for i, k := range keys {
		if k.isRow() {
			continue
		}
		if n, ok := found[storageVolumePair(k.First, k.Second)]; ok {
			out[i] = n
		}
	}
	return out, nil
}

func storageVolumePage(res query.Result[resourcegroup.StorageVolumeRelation]) *gen.ResourceGroupStorageVolumePage {
	out := &gen.ResourceGroupStorageVolumePage{Items: make([]*gen.ResourceGroupStorageVolume, 0, len(res.Items)), TotalCount: res.Total}
	for _, rel := range res.Items {
		out.Items = append(out.Items, storageVolumeNode(rel))
	}
	return out
}

func storageVolumeFilter(f gen.ResourceGroupStorageVolumeFilter) resourcegroup.StorageVolumeFilter {
	return resourcegroup.StorageVolumeFilter{
		ResourceGroupID: uuidFilter(f.ResourceGroupID), StorageVolumeID: uuidFilter(f.StorageVolumeID), Enabled: f.Enabled, IsDefault: f.IsDefault,
	}
}

func adminStorageVolumeFilter(f gen.AdminResourceGroupStorageVolumeFilter) resourcegroup.StorageVolumeFilter {
	out := storageVolumeFilter(gen.ResourceGroupStorageVolumeFilter{
		ResourceGroupID: f.ResourceGroupID, StorageVolumeID: f.StorageVolumeID, Enabled: f.Enabled, IsDefault: f.IsDefault,
	})
	out.And, out.Or, out.Not = nestedAdminStorageVolumeFilters(f.And), nestedAdminStorageVolumeFilters(f.Or), nestedAdminStorageVolumeFilters(f.Not)
	return out
}

func nestedAdminStorageVolumeFilters(list []*gen.AdminResourceGroupStorageVolumeFilter) []resourcegroup.StorageVolumeFilter {
	if list == nil {
		return nil
	}
	out := make([]resourcegroup.StorageVolumeFilter, len(list))
	for i, f := range list {
		out[i] = adminStorageVolumeFilter(*f)
	}
	return out
}

func (r *Resolver) storageVolumeList(ctx context.Context, group uuid.UUID, filter *gen.ResourceGroupStorageVolumeFilter, limit, offset *int) (*gen.ResourceGroupStorageVolumePage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.StorageVolumeListInput{ResourceGroups: []entity.ResourceGroupID{resourceGroupID(group)}, Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = storageVolumeFilter(*filter)
	}
	res, err := r.ResourceGroupStorageVolumes.List(ctx, in)
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	return storageVolumePage(res.Successes[0].Page), nil
}

func (r *Resolver) storageVolumeSearch(ctx context.Context, filter *gen.AdminResourceGroupStorageVolumeFilter, limit, offset *int) (*gen.ResourceGroupStorageVolumePage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.StorageVolumeSearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = adminStorageVolumeFilter(*filter)
	}
	res, err := r.ResourceGroupStorageVolumes.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return storageVolumePage(res), nil
}

// scopedResourceGroupScopes lists the scopes of a request: the domains, the projects, then the users.
func scopedResourceGroupScopes(s gen.ResourceGroupScope) []resourcegroup.Scope {
	var out []resourcegroup.Scope
	for _, id := range s.DomainIds {
		out = append(out, resourcegroup.DomainScope(entity.NewID[entity.DomainKind](id)))
	}
	for _, id := range s.ProjectIds {
		out = append(out, resourcegroup.ProjectScope(entity.NewID[entity.ProjectKind](id)))
	}
	for _, id := range s.UserIds {
		out = append(out, resourcegroup.UserScope(entity.NewID[entity.UserKind](id)))
	}
	return out
}

// scopedResourceGroupFilter converts the filter of the scoped search. A filter on a relation
// is not supported.
func scopedResourceGroupFilter(f gen.ScopedResourceGroupFilter) (resourcegroup.Filter, error) {
	if f.Domains != nil || f.Projects != nil || f.Users != nil || f.Sessions != nil || f.Deployments != nil {
		return resourcegroup.Filter{}, resourcegroupapi.InvalidFilter(resourcegroupapi.UnsupportedRelationFilter)
	}
	out := resourcegroup.Filter{
		EntityID: uuidFilter(f.EntityID), IsActive: f.IsActive, IsPublic: f.IsPublic, IsDefault: f.IsDefault,
		SchedulingProfileID: uuidFilter(f.SchedulingProfileID), SessionProfileID: uuidFilter(f.SessionProfileID),
		CreatedAt: timeFilter(f.CreatedAt), Name: stringFilter(f.Name), Description: stringFilter(f.Description),
		Labels: entityLabelRelationFilter(f.Labels),
	}
	var err error
	if out.And, err = nestedScopedResourceGroupFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedScopedResourceGroupFilters(f.Or); err != nil {
		return out, err
	}
	if out.Not, err = nestedScopedResourceGroupFilters(f.Not); err != nil {
		return out, err
	}
	return out, nil
}

func nestedScopedResourceGroupFilters(list []*gen.ScopedResourceGroupFilter) ([]resourcegroup.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]resourcegroup.Filter, len(list))
	for i, f := range list {
		c, err := scopedResourceGroupFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// scopedResourceGroups runs the scoped search of resource groups and converts the page.
func (r *Resolver) scopedResourceGroups(ctx context.Context, scopes []resourcegroup.Scope, in resourcegroup.SearchInput) (*gen.ResourceGroupPage, error) {
	res, err := r.ResourceGroups.ScopedSearch(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	items, err := r.resourceGroupList(ctx, res.Items, false)
	if err != nil {
		return nil, err
	}
	return &gen.ResourceGroupPage{Items: items, TotalCount: res.Total}, nil
}

// plainResourceGroupFilter converts the filter of a resource group field of a project or a user.
func plainResourceGroupFilter(f *gen.ResourceGroupFilter) (resourcegroup.Filter, error) {
	if f == nil {
		return resourcegroup.Filter{}, nil
	}
	return scopedResourceGroupFilter(gen.ScopedResourceGroupFilter{
		EntityID: f.EntityID, Name: f.Name, Description: f.Description, IsActive: f.IsActive, IsPublic: f.IsPublic,
		IsDefault: f.IsDefault, SchedulingProfileID: f.SchedulingProfileID, SessionProfileID: f.SessionProfileID, CreatedAt: f.CreatedAt,
	})
}

// scopedFieldResourceGroups reads the resource groups of the scope of a project or a user.
func (r *Resolver) scopedFieldResourceGroups(ctx context.Context, scope resourcegroup.Scope, filter *gen.ResourceGroupFilter, orderBy []*gen.ResourceGroupOrderBy, limit, offset *int) (*gen.ResourceGroupPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if in.Filter, err = plainResourceGroupFilter(filter); err != nil {
		return nil, err
	}
	if orderBy != nil {
		in.Order = resourceGroupOrders(orderBy)
	}
	return r.scopedResourceGroups(ctx, []resourcegroup.Scope{scope}, in)
}

func (r *Resolver) projectResourceGroups(ctx context.Context, id uuid.UUID, filter *gen.ResourceGroupFilter, orderBy []*gen.ResourceGroupOrderBy, limit, offset *int) (*gen.ResourceGroupPage, error) {
	return r.scopedFieldResourceGroups(ctx, resourcegroup.ProjectScope(entity.NewID[entity.ProjectKind](id)), filter, orderBy, limit, offset)
}

func (r *Resolver) userResourceGroups(ctx context.Context, id uuid.UUID, filter *gen.ResourceGroupFilter, orderBy []*gen.ResourceGroupOrderBy, limit, offset *int) (*gen.ResourceGroupPage, error) {
	return r.scopedFieldResourceGroups(ctx, resourcegroup.UserScope(entity.NewID[entity.UserKind](id)), filter, orderBy, limit, offset)
}
