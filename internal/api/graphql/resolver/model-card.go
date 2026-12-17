package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/modelcardapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// modelCardTypeName is the GraphQL type name of a model card, the type name of its Relay id.
const modelCardTypeName = "ModelCard"

// The type names of the entities a model card refers to, as their node loaders are keyed.
const (
	modelCardProjectTypeName = "Project"
	modelCardVFolderTypeName = "VFolder"
	modelCardUserTypeName    = "User"
)

func modelCardID(id uuid.UUID) entity.ModelCardID { return entity.NewID[entity.ModelCardKind](id) }

func modelCardIDs(ids []uuid.UUID) []entity.ModelCardID {
	out := make([]entity.ModelCardID, len(ids))
	for i, id := range ids {
		out[i] = modelCardID(id)
	}
	return out
}

func modelCardAccessLevel(l modelcard.AccessLevel) gen.ModelCardAccessLevel {
	if l == modelcard.AccessPublic {
		return gen.ModelCardAccessLevelPublic
	}
	return gen.ModelCardAccessLevelInternal
}

func modelCardDomainAccessLevel(l *gen.ModelCardAccessLevel) *modelcard.AccessLevel {
	if l == nil {
		return nil
	}
	v := modelcard.AccessInternal
	if *l == gen.ModelCardAccessLevelPublic {
		v = modelcard.AccessPublic
	}
	return &v
}

func modelCardNode(v modelcard.ModelCard) *gen.ModelCard {
	out := &gen.ModelCard{
		ID: compat.EncodeID(modelCardTypeName, v.ID), EntityID: v.ID.UUID(), Name: v.Name,
		ProjectID: v.ProjectID.UUID(), VfolderID: v.VFolderID.UUID(),
		Author: v.Author, Title: v.Title, ModelVersion: v.ModelVersion, Description: v.Description, Task: v.Task,
		Category: v.Category, Architecture: v.Architecture, License: v.License, Readme: v.Readme,
		Framework: modelCardStrings(v.Framework), Label: modelCardStrings(v.Label), AccessLevel: modelCardAccessLevel(v.AccessLevel),
		ResourceRequirements: make([]*gen.ModelCardResourceRequirement, len(v.Requirements)),
		CreatedAt:            v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.CreatorID != nil {
		id := v.CreatorID.UUID()
		out.CreatorID = &id
	}
	for i, r := range v.Requirements {
		out.ResourceRequirements[i] = &gen.ModelCardResourceRequirement{SlotName: r.SlotName, MinQuantity: scalar.Decimal(r.MinQuantity)}
	}
	return out
}

func modelCardStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func modelCardPayload(res query.Partial[entity.ModelCardID, modelcard.ModelCard]) *gen.PartialBulkModelCardPayload {
	out := &gen.PartialBulkModelCardPayload{
		Successes: make([]*gen.ModelCard, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, modelCardNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: modelcardapi.FailureMessage(f.Err)})
	}
	return out
}

func modelCardPage(res query.Result[modelcard.ModelCard]) *gen.ModelCardPage {
	out := &gen.ModelCardPage{Items: make([]*gen.ModelCard, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, modelCardNode(v))
	}
	return out
}

func modelCardRequirements(in []*gen.ModelCardResourceRequirementInput) []modelcard.Requirement {
	if in == nil {
		return nil
	}
	out := make([]modelcard.Requirement, len(in))
	for i, r := range in {
		out[i] = modelcard.Requirement{SlotName: r.SlotName, MinQuantity: string(r.MinQuantity)}
	}
	return out
}

func modelCardCreateInput(in gen.CreateModelCardInput) modelcard.CreateInput {
	return modelcard.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](in.ProjectID), Name: in.Name, VFolderID: entity.NewID[entity.VFolderKind](in.VfolderID),
		Author: in.Author, Title: in.Title, ModelVersion: in.ModelVersion, Description: in.Description, Task: in.Task,
		Category: in.Category, Architecture: in.Architecture, License: in.License, Readme: in.Readme,
		Framework: in.Framework, Label: in.Label, AccessLevel: modelCardDomainAccessLevel(in.AccessLevel),
		Requirements: modelCardRequirements(in.ResourceRequirements),
	}
}

func modelCardUpdateInput(in gen.UpdateModelCardInput) modelcard.UpdateInput {
	out := modelcard.UpdateInput{
		Name: in.Name, Author: presetOmittable[string](in.Author), Title: presetOmittable[string](in.Title),
		ModelVersion: presetOmittable[string](in.ModelVersion), Description: presetOmittable[string](in.Description),
		Task: presetOmittable[string](in.Task), Category: presetOmittable[string](in.Category),
		Architecture: presetOmittable[string](in.Architecture), License: presetOmittable[string](in.License),
		Readme: presetOmittable[string](in.Readme), Framework: in.Framework, Label: in.Label,
		AccessLevel: modelCardDomainAccessLevel(in.AccessLevel), Requirements: modelCardRequirements(in.ResourceRequirements),
	}
	if in.VfolderID != nil {
		id := entity.NewID[entity.VFolderKind](*in.VfolderID)
		out.VFolderID = &id
	}
	return out
}

func modelCardScopes(s gen.ModelCardScope) []modelcard.Scope {
	out := make([]modelcard.Scope, 0, len(s.DomainIds)+len(s.ProjectIds)+len(s.UserIds))
	for _, id := range s.DomainIds {
		out = append(out, modelcard.DomainScope(entity.NewID[entity.DomainKind](id)))
	}
	for _, id := range s.ProjectIds {
		out = append(out, modelcard.ProjectScope(entity.NewID[entity.ProjectKind](id)))
	}
	for _, id := range s.UserIds {
		out = append(out, modelcard.UserScope(entity.NewID[entity.UserKind](id)))
	}
	return out
}

func modelCardOrders(keys []*gen.ModelCardOrderBy) []query.Order[modelcard.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[modelcard.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[modelcard.OrderField]{Field: modelcard.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[modelcard.OrderField]{Field: modelcard.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[modelcard.OrderField]{Field: modelcard.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func modelCardBaseFilter(f gen.ModelCardFilter) modelcard.Filter {
	out := modelcard.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), ProjectID: uuidFilter(f.ProjectID),
		VFolderID: uuidFilter(f.VfolderID), CreatorID: uuidFilter(f.CreatorID), Author: stringFilter(f.Author),
		Title: stringFilter(f.Title), ModelVersion: stringFilter(f.ModelVersion), Task: stringFilter(f.Task),
		Category: stringFilter(f.Category), Architecture: stringFilter(f.Architecture), Framework: stringFilter(f.Framework),
		Label: stringFilter(f.Label), License: stringFilter(f.License),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if a := f.AccessLevel; a != nil {
		out.AccessLevel = enumFilter[gen.ModelCardAccessLevel, modelcard.AccessLevel](a.Equals, a.NotEquals, a.In, a.NotIn)
	}
	return out
}

func modelCardAdminFilter(f gen.AdminModelCardFilter) modelcard.Filter {
	out := modelCardBaseFilter(gen.ModelCardFilter{
		EntityID: f.EntityID, Name: f.Name, ProjectID: f.ProjectID, VfolderID: f.VfolderID, CreatorID: f.CreatorID, Author: f.Author,
		Title: f.Title, ModelVersion: f.ModelVersion, Task: f.Task, Category: f.Category, Architecture: f.Architecture,
		Framework: f.Framework, Label: f.Label, License: f.License, AccessLevel: f.AccessLevel, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And = modelCardNested(f.And, modelCardAdminFilter)
	out.Or = modelCardNested(f.Or, modelCardAdminFilter)
	out.Not = modelCardNested(f.Not, modelCardAdminFilter)
	return out
}

func modelCardScopedFilter(f gen.ScopedModelCardFilter) modelcard.Filter {
	out := modelCardBaseFilter(gen.ModelCardFilter{
		EntityID: f.EntityID, Name: f.Name, ProjectID: f.ProjectID, VfolderID: f.VfolderID, CreatorID: f.CreatorID, Author: f.Author,
		Title: f.Title, ModelVersion: f.ModelVersion, Task: f.Task, Category: f.Category, Architecture: f.Architecture,
		Framework: f.Framework, Label: f.Label, License: f.License, AccessLevel: f.AccessLevel, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And = modelCardNested(f.And, modelCardScopedFilter)
	out.Or = modelCardNested(f.Or, modelCardScopedFilter)
	out.Not = modelCardNested(f.Not, modelCardScopedFilter)
	return out
}

func modelCardNested[F any](list []*F, convert func(F) modelcard.Filter) []modelcard.Filter {
	if list == nil {
		return nil
	}
	out := make([]modelcard.Filter, len(list))
	for i, f := range list {
		out[i] = convert(*f)
	}
	return out
}

// modelCardNodes is the batch function of the ModelCard loader: it reads the model cards of
// keys in one bulk get and answers one node per key, in the order of keys. One that is missing
// or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) modelCardNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ModelCardID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, modelCardID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ModelCards.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ModelCard, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = modelCardNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
