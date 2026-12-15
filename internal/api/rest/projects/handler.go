package projectsrest

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag. An operation whose
// store does not exist yet answers not-implemented.
type Handler struct {
	ops projectapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops projectapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// CreateProject creates a general project in a domain.
func (h *Handler) CreateProject(ctx context.Context, req gen.CreateProjectRequestObject) (gen.CreateProjectResponseObject, error) {
	b := req.Body
	p, err := h.ops.Create(ctx, project.CreateInput{
		DomainID:         entity.NewID[entity.DomainKind](b.DomainId),
		Name:             b.Name,
		Description:      b.Description,
		IntegrationName:  b.IntegrationName,
		ResourcePolicyID: idOf[entity.ResourcePolicyKind](b.ResourcePolicyId),
		StoragePolicyID:  idOf[entity.StoragePolicyKind](b.StoragePolicyId),
		StorageProfileID: idOf[entity.StorageProfileKind](b.StorageProfileId),
		SessionProfileID: idOf[entity.SessionProfileKind](b.SessionProfileId),
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateProject201JSONResponse(response(p)), nil
}

// GetProject reads one project.
func (h *Handler) GetProject(ctx context.Context, req gen.GetProjectRequestObject) (gen.GetProjectResponseObject, error) {
	p, err := h.ops.Get(ctx, projectID(req.ProjectId))
	if err != nil {
		return nil, err
	}
	return gen.GetProject200JSONResponse(response(p)), nil
}

// AdminSearchProjects reads one page of projects.
func (h *Handler) AdminSearchProjects(ctx context.Context, req gen.AdminSearchProjectsRequestObject) (gen.AdminSearchProjectsResponseObject, error) {
	var in project.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ProjectPage{Items: make([]gen.Project, 0, len(res.Items)), TotalCount: res.Total}
	for _, p := range res.Items {
		out.Items = append(out.Items, response(p))
	}
	return gen.AdminSearchProjects200JSONResponse(out), nil
}

// UpdateProject changes the fields sent.
func (h *Handler) UpdateProject(ctx context.Context, req gen.UpdateProjectRequestObject) (gen.UpdateProjectResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	p, err := h.ops.Update(ctx, projectID(req.ProjectId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateProject200JSONResponse(response(p)), nil
}

// DeleteProject soft deletes a project.
func (h *Handler) DeleteProject(ctx context.Context, req gen.DeleteProjectRequestObject) (gen.DeleteProjectResponseObject, error) {
	p, err := h.ops.SoftDelete(ctx, projectID(req.ProjectId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteProject200JSONResponse(response(p)), nil
}

// RestoreProject restores a soft deleted project.
func (h *Handler) RestoreProject(ctx context.Context, req gen.RestoreProjectRequestObject) (gen.RestoreProjectResponseObject, error) {
	p, err := h.ops.Restore(ctx, projectID(req.ProjectId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreProject200JSONResponse(response(p)), nil
}

// PurgeProject requests the permanent deletion of a soft deleted project.
func (h *Handler) PurgeProject(ctx context.Context, req gen.PurgeProjectRequestObject) (gen.PurgeProjectResponseObject, error) {
	p, err := h.ops.Purge(ctx, projectID(req.ProjectId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeProject202JSONResponse(response(p)), nil
}

// PartialBulkUpdateProject updates each project of the items.
func (h *Handler) PartialBulkUpdateProject(ctx context.Context, req gen.PartialBulkUpdateProjectRequestObject) (gen.PartialBulkUpdateProjectResponseObject, error) {
	items := make([]project.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = project.UpdateItem{ID: projectID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateProject200JSONResponse(payload(res)), nil
}

// PartialBulkDeleteProject soft deletes each project of the ids.
func (h *Handler) PartialBulkDeleteProject(ctx context.Context, req gen.PartialBulkDeleteProjectRequestObject) (gen.PartialBulkDeleteProjectResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, projectIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteProject200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreProject restores each project of the ids.
func (h *Handler) PartialBulkRestoreProject(ctx context.Context, req gen.PartialBulkRestoreProjectRequestObject) (gen.PartialBulkRestoreProjectResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, projectIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreProject200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeProject requests the permanent deletion of each project of the ids.
func (h *Handler) PartialBulkPurgeProject(ctx context.Context, req gen.PartialBulkPurgeProjectRequestObject) (gen.PartialBulkPurgeProjectResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, projectIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeProject202JSONResponse(payload(res)), nil
}

// JoinProjectUsers puts the users on the project.
func (h *Handler) JoinProjectUsers(ctx context.Context, req gen.JoinProjectUsersRequestObject) (gen.JoinProjectUsersResponseObject, error) {
	in := project.MembershipInput{ProjectID: projectID(req.ProjectId), UserIDs: userIDs(req.Body.UserIds), RoleID: idOf[entity.RoleKind](req.Body.RoleId)}
	changed, err := h.ops.Join(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.JoinProjectUsers200JSONResponse(gen.ProjectMembershipPayload{ChangedUserIds: uuids(changed)}), nil
}

// LeaveProjectUsers takes the users off the project.
func (h *Handler) LeaveProjectUsers(ctx context.Context, req gen.LeaveProjectUsersRequestObject) (gen.LeaveProjectUsersResponseObject, error) {
	changed, err := h.ops.Leave(ctx, project.MembershipInput{ProjectID: projectID(req.ProjectId), UserIDs: userIDs(req.Body.UserIds)})
	if err != nil {
		return nil, err
	}
	return gen.LeaveProjectUsers200JSONResponse(gen.ProjectMembershipPayload{ChangedUserIds: uuids(changed)}), nil
}

func notImplemented(op errcode.Operation) error {
	return errcode.NewEntity(project.Type(), op, errcode.NotImplemented)
}

// AdminAggregateProjects is not implemented: the project store has no aggregate yet.
func (h *Handler) AdminAggregateProjects(context.Context, gen.AdminAggregateProjectsRequestObject) (gen.AdminAggregateProjectsResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// MySearchProjects is not implemented: the project search has no user scope yet.
func (h *Handler) MySearchProjects(context.Context, gen.MySearchProjectsRequestObject) (gen.MySearchProjectsResponseObject, error) {
	return nil, notImplemented(errcode.Search)
}

// ScopedSearchProjects is not implemented: the project search has no scope yet.
func (h *Handler) ScopedSearchProjects(context.Context, gen.ScopedSearchProjectsRequestObject) (gen.ScopedSearchProjectsResponseObject, error) {
	return nil, notImplemented(errcode.Search)
}

// PartialBulkCreateProject is not implemented: the project store has no partial bulk create yet.
func (h *Handler) PartialBulkCreateProject(context.Context, gen.PartialBulkCreateProjectRequestObject) (gen.PartialBulkCreateProjectResponseObject, error) {
	return nil, notImplemented(errcode.Create)
}

// AdminSearchProjectsCursor is not implemented: the project store has no cursor search yet.
func (h *Handler) AdminSearchProjectsCursor(context.Context, gen.AdminSearchProjectsCursorRequestObject) (gen.AdminSearchProjectsCursorResponseObject, error) {
	return nil, notImplemented(errcode.Search)
}

func projectID(id openapi_types.UUID) entity.ProjectID { return entity.NewID[entity.ProjectKind](id) }

func projectIDs(ids []openapi_types.UUID) []entity.ProjectID {
	out := make([]entity.ProjectID, len(ids))
	for i, id := range ids {
		out[i] = projectID(id)
	}
	return out
}

func userIDs(ids []openapi_types.UUID) []entity.UserID {
	out := make([]entity.UserID, len(ids))
	for i, id := range ids {
		out[i] = entity.NewID[entity.UserKind](id)
	}
	return out
}

func uuids(ids []entity.UserID) []openapi_types.UUID {
	out := make([]openapi_types.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

func idOf[K entity.Kind](p *openapi_types.UUID) *entity.ID[K] {
	if p == nil {
		return nil
	}
	id := entity.NewID[K](*p)
	return &id
}

// updateInput converts an update body. A field left out is omitted and one sent as null is
// cleared.
func updateInput(b gen.UpdateProjectInput) (project.UpdateInput, error) {
	in := project.UpdateInput{Description: b.Description, IntegrationName: b.IntegrationName}
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	var err error
	if in.ResourcePolicyID, err = nullableID[entity.ResourcePolicyKind](b.ResourcePolicyId); err != nil {
		return project.UpdateInput{}, err
	}
	if in.StoragePolicyID, err = nullableID[entity.StoragePolicyKind](b.StoragePolicyId); err != nil {
		return project.UpdateInput{}, err
	}
	if in.StorageProfileID, err = nullableID[entity.StorageProfileKind](b.StorageProfileId); err != nil {
		return project.UpdateInput{}, err
	}
	if in.SessionProfileID, err = nullableID[entity.SessionProfileKind](b.SessionProfileId); err != nil {
		return project.UpdateInput{}, err
	}
	return in, nil
}

// nullableID converts an id sent as a string: left out is omitted, null clears it.
func nullableID[K entity.Kind](v patch.Value[string]) (patch.Value[entity.ID[K]], error) {
	switch {
	case v.IsOmitted():
		return patch.Value[entity.ID[K]]{}, nil
	case v.IsNull():
		return patch.Null[entity.ID[K]](), nil
	}
	s, _ := v.Get()
	id, err := uuid.Parse(s)
	if err != nil {
		return patch.Value[entity.ID[K]]{}, projectapi.InvalidInput(errcode.Update, fmt.Sprintf("%q is not a UUID", s))
	}
	return patch.Set(entity.NewID[K](id)), nil
}

func optID[K entity.Kind](id *entity.ID[K]) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}

func response(p project.Project) gen.Project {
	out := gen.Project{
		Id:                       p.ID.UUID(),
		Name:                     p.Name,
		Description:              p.Description,
		IntegrationName:          p.IntegrationName,
		Type:                     gen.ProjectType(strings.ReplaceAll(string(p.Type), "-", "_")),
		DomainId:                 p.DomainID.UUID(),
		CreatorId:                optID(p.CreatorID),
		ResourcePolicyId:         optID(p.ResourcePolicyID),
		StoragePolicyId:          optID(p.StoragePolicyID),
		StorageProfileId:         optID(p.StorageProfileID),
		SessionProfileId:         optID(p.SessionProfileID),
		State:                    gen.ProjectState(p.State),
		CreatedAt:                p.CreatedAt,
		UpdatedAt:                p.UpdatedAt,
		ResourceGroupAssignments: []gen.ProjectResourceGroupAssignment{},
		StorageGroupAssignments:  []gen.ProjectStorageGroupAssignment{},
	}
	if p.DesiredState != lifecycle.NoRequest {
		s := gen.ProjectDesiredState(p.DesiredState)
		out.DesiredState = &s
	}
	return out
}

func payload(res query.Partial[entity.ProjectID, project.Project]) gen.PartialBulkProjectPayload {
	out := gen.PartialBulkProjectPayload{
		Successes: make([]gen.Project, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, p := range res.Successes {
		out.Successes = append(out.Successes, response(p))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: projectapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.ProjectOrderBy) ([]query.Order[project.OrderField], error) {
	out := make([]query.Order[project.OrderField], 0, len(keys))
	for _, k := range keys {
		var field project.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = project.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = project.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = project.OrderName, *k.Name
		default:
			continue
		}
		d, err := direction(dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[project.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

// direction converts an order direction; a value that is not asc or desc is invalid input.
func direction(dir gen.OrderDirection) (query.Direction, error) {
	switch dir {
	case gen.Asc:
		return query.Asc, nil
	case gen.Desc:
		return query.Desc, nil
	}
	return query.Asc, projectapi.InvalidFilter(fmt.Sprintf("%q is not an order direction", string(dir)))
}

// globalFilter converts the filter of the admin search. The filters on the relations of a
// project (domain, users, containerRegistries, labels) have no counterpart in
// project.Filter, so a request that sets one is rejected rather than ignored.
func globalFilter(f gen.AdminProjectFilter) (project.Filter, error) {
	if f.Domain != nil || f.Users != nil || f.ContainerRegistries != nil || f.Labels != nil {
		return project.Filter{}, projectapi.InvalidFilter("the filters on domain, users, containerRegistries and labels are not supported")
	}
	out, err := baseFilter(f)
	if err != nil {
		return project.Filter{}, err
	}
	if out.And, err = nested(f.AND); err != nil {
		return project.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return project.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return project.Filter{}, err
	}
	return out, nil
}

// nested converts the list of a nested filter; a nil list is nil.
func nested(list *[]gen.AdminProjectFilter) ([]project.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]project.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// baseFilter converts the fields of the entity.
func baseFilter(f gen.AdminProjectFilter) (project.Filter, error) {
	var out project.Filter
	var err error
	for _, m := range []struct {
		dst **query.StringFilter
		src *gen.StringFilter
	}{
		{&out.Name, f.Name}, {&out.Description, f.Description}, {&out.IntegrationName, f.IntegrationName},
	} {
		if *m.dst, err = stringFilter(m.src); err != nil {
			return out, err
		}
	}
	out.EntityID, out.DomainID, out.CreatorID = uuidFilter(f.Id), uuidFilter(f.DomainId), uuidFilter(f.CreatorId)
	out.ResourcePolicyID, out.StoragePolicyID = uuidFilter(f.ResourcePolicyId), uuidFilter(f.StoragePolicyId)
	out.StorageProfileID, out.SessionProfileID = uuidFilter(f.StorageProfileId), uuidFilter(f.SessionProfileId)
	if s := f.Type; s != nil {
		if out.Type, err = enumFilter[gen.ProjectType, project.Kind](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
		kindNames(out.Type)
	}
	if s := f.State; s != nil {
		if out.State, err = enumFilter[gen.ProjectState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = enumFilter[gen.ProjectDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	return out, nil
}

// validEnum is a generated enum type: the request validation does not check its values.
type validEnum interface {
	~string
	Valid() bool
}

// enumFilter converts the operators of a generated enum filter to the filter of the
// domain type D. A value that is not a member of the enum is invalid input.
func enumFilter[G validEnum, D ~string](equals, notEquals *G, in, notIn *[]G) (*query.EnumFilter[D], error) {
	out := &query.EnumFilter[D]{}
	one := func(v *G) (*D, error) {
		if v == nil {
			return nil, nil
		}
		if !(*v).Valid() {
			return nil, projectapi.InvalidFilter(fmt.Sprintf("%q is not a value of the enum", string(*v)))
		}
		c := D(*v)
		return &c, nil
	}
	many := func(vs *[]G) ([]D, error) {
		if vs == nil {
			return nil, nil
		}
		out := make([]D, len(*vs))
		for i, v := range *vs {
			c, err := one(&v)
			if err != nil {
				return nil, err
			}
			out[i] = *c
		}
		return out, nil
	}
	var err error
	if out.Equals, err = one(equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(notEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(in); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(notIn); err != nil {
		return nil, err
	}
	return out, nil
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	out := &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals}
	if f.In != nil {
		out.In = *f.In
	}
	if f.NotIn != nil {
		out.NotIn = *f.NotIn
	}
	return out
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

// stringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func stringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
	if f == nil {
		return nil, nil
	}
	if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
		return nil, projectapi.InvalidFilter(projectapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}

// kindNames changes the model_store of the enum to the model-store of project.Kind.
func kindNames(f *query.EnumFilter[project.Kind]) {
	fix := func(k project.Kind) project.Kind { return project.Kind(strings.ReplaceAll(string(k), "_", "-")) }
	if f.Equals != nil {
		v := fix(*f.Equals)
		f.Equals = &v
	}
	if f.NotEquals != nil {
		v := fix(*f.NotEquals)
		f.NotEquals = &v
	}
	for i := range f.In {
		f.In[i] = fix(f.In[i])
	}
	for i := range f.NotIn {
		f.NotIn[i] = fix(f.NotIn[i])
	}
}
