package projectsrest

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops     projectapi.Ops
	storage StorageAssignments
	images  projectapi.ImageReader
	export  *exportapi.Exporter
}

// Stores are what the routes of the tag read: the Ops of the entity, the storage group
// assignments and the image Ops that search the images of a project.
type Stores struct {
	Ops     projectapi.Ops
	Storage StorageAssignments
	Images  projectapi.ImageReader
	// Export holds the limits of the CSV exports.
	Export *exportapi.Exporter
}

// StorageAssignments reads the storage group assignments of each project, for the field of the
// response that lists them.
type StorageAssignments interface {
	ProjectAssignmentLists(ctx context.Context, ids []entity.ProjectID) (query.Partial[entity.ProjectID, storagegroup.ProjectAssignmentList], error)
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, stores Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Ops, storage: stores.Storage, images: stores.Images, export: stores.Export}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// CreateProject creates a general or model-store project in a domain.
func (h *Handler) CreateProject(ctx context.Context, req gen.CreateProjectRequestObject) (gen.CreateProjectResponseObject, error) {
	p, err := h.ops.Create(ctx, createInput(*req.Body))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, p, false)
	if err != nil {
		return nil, err
	}
	return gen.CreateProject201JSONResponse(out), nil
}

func createInput(b gen.CreateProjectInput) project.CreateInput {
	var kind *project.Kind
	if b.Type != nil {
		k := storedKind(project.Kind(*b.Type))
		kind = &k
	}
	return project.CreateInput{
		Type:             kind,
		DomainID:         entity.NewID[entity.DomainKind](b.DomainId),
		Name:             b.Name,
		Description:      b.Description,
		IntegrationName:  b.IntegrationName,
		ResourcePolicyID: idOf[entity.ResourcePolicyKind](b.ResourcePolicyId),
		StoragePolicyID:  idOf[entity.StoragePolicyKind](b.StoragePolicyId),
		StorageProfileID: idOf[entity.StorageProfileKind](b.StorageProfileId),
		SessionProfileID: idOf[entity.SessionProfileKind](b.SessionProfileId),
	}
}

// GetProject reads one project.
func (h *Handler) GetProject(ctx context.Context, req gen.GetProjectRequestObject) (gen.GetProjectResponseObject, error) {
	p, err := h.ops.Get(ctx, projectID(req.ProjectId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, p, true)
	if err != nil {
		return nil, err
	}
	return gen.GetProject200JSONResponse(out), nil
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
	out, err := h.page(ctx, res)
	if err != nil {
		return nil, err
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
	out, err := h.respond(ctx, p, false)
	if err != nil {
		return nil, err
	}
	return gen.UpdateProject200JSONResponse(out), nil
}

// DeleteProject soft deletes a project.
func (h *Handler) DeleteProject(ctx context.Context, req gen.DeleteProjectRequestObject) (gen.DeleteProjectResponseObject, error) {
	p, err := h.ops.SoftDelete(ctx, projectID(req.ProjectId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, p, false)
	if err != nil {
		return nil, err
	}
	return gen.DeleteProject200JSONResponse(out), nil
}

// RestoreProject restores a soft deleted project.
func (h *Handler) RestoreProject(ctx context.Context, req gen.RestoreProjectRequestObject) (gen.RestoreProjectResponseObject, error) {
	p, err := h.ops.Restore(ctx, projectID(req.ProjectId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, p, false)
	if err != nil {
		return nil, err
	}
	return gen.RestoreProject200JSONResponse(out), nil
}

// PurgeProject requests the permanent deletion of a soft deleted project.
func (h *Handler) PurgeProject(ctx context.Context, req gen.PurgeProjectRequestObject) (gen.PurgeProjectResponseObject, error) {
	p, err := h.ops.Purge(ctx, projectID(req.ProjectId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, p, false)
	if err != nil {
		return nil, err
	}
	return gen.PurgeProject202JSONResponse(out), nil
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
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateProject200JSONResponse(out), nil
}

// PartialBulkDeleteProject soft deletes each project of the ids.
func (h *Handler) PartialBulkDeleteProject(ctx context.Context, req gen.PartialBulkDeleteProjectRequestObject) (gen.PartialBulkDeleteProjectResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, projectIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteProject200JSONResponse(out), nil
}

// PartialBulkRestoreProject restores each project of the ids.
func (h *Handler) PartialBulkRestoreProject(ctx context.Context, req gen.PartialBulkRestoreProjectRequestObject) (gen.PartialBulkRestoreProjectResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, projectIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreProject200JSONResponse(out), nil
}

// PartialBulkPurgeProject requests the permanent deletion of each project of the ids.
func (h *Handler) PartialBulkPurgeProject(ctx context.Context, req gen.PartialBulkPurgeProjectRequestObject) (gen.PartialBulkPurgeProjectResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, projectIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeProject202JSONResponse(out), nil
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

// AdminAggregateProjects computes the values of the projects in total and for each group.
func (h *Handler) AdminAggregateProjects(ctx context.Context, req gen.AdminAggregateProjectsRequestObject) (gen.AdminAggregateProjectsResponseObject, error) {
	var in project.AggregateInput
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		var err error
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.GroupBy, err = aggregateGroups(b.GroupBy); err != nil {
			return nil, err
		}
		if b.OrderBy != nil {
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateProjects200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// MySearchProjects reads one page of the projects of the user the request runs as.
func (h *Handler) MySearchProjects(ctx context.Context, req gen.MySearchProjectsRequestObject) (gen.MySearchProjectsResponseObject, error) {
	var in project.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = scopedFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := h.page(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.MySearchProjects200JSONResponse(out), nil
}

// ScopedSearchProjects reads one page of the projects of the scopes.
func (h *Handler) ScopedSearchProjects(ctx context.Context, req gen.ScopedSearchProjectsRequestObject) (gen.ScopedSearchProjectsResponseObject, error) {
	b := req.Body
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := project.SearchInput{Page: page}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes(b.Scope), in)
	if err != nil {
		return nil, err
	}
	out, err := h.page(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchProjects200JSONResponse(out), nil
}

// PartialBulkCreateProject creates each project of the items. The projects that were created
// are listed with their assignments, and each item that was not is in failed with its position.
func (h *Handler) PartialBulkCreateProject(ctx context.Context, req gen.PartialBulkCreateProjectRequestObject) (gen.PartialBulkCreateProjectResponseObject, error) {
	items := make([]project.CreateInput, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = createInput(it)
	}
	res, err := h.ops.PartialBulkCreate(ctx, items)
	if err != nil {
		return nil, err
	}
	succ, err := h.responses(ctx, res.Successes, false)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkCreateProjectPayload{Successes: succ, Failed: make([]gen.PartialBulkCreateFailure, 0, len(res.Failed))}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkCreateFailure{Index: f.ID, Message: projectapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkCreateProject200JSONResponse(out), nil
}

// AdminSearchProjectsCursor reads the projects after a cursor.
func (h *Handler) AdminSearchProjectsCursor(ctx context.Context, req gen.AdminSearchProjectsCursorRequestObject) (gen.AdminSearchProjectsCursorResponseObject, error) {
	var in project.CursorInput
	if b := req.Body; b != nil {
		in.First, in.After = b.Limit, b.After
		if b.Filter != nil {
			f, err := globalFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
	}
	page, err := h.ops.GlobalCursorSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	projects := make([]project.Project, len(page.Items))
	for i, it := range page.Items {
		projects[i] = it.Project
	}
	nodes, err := h.responses(ctx, projects, true)
	if err != nil {
		return nil, err
	}
	out := gen.ProjectConnection{Edges: make([]gen.ProjectEdge, len(page.Items)), PageInfo: gen.PageInfo{HasNextPage: page.HasNext}}
	for i, it := range page.Items {
		out.Edges[i] = gen.ProjectEdge{Cursor: it.Cursor, Node: nodes[i]}
	}
	if n := len(page.Items); n > 0 {
		out.PageInfo.StartCursor = &page.Items[0].Cursor
		out.PageInfo.EndCursor = &page.Items[n-1].Cursor
	}
	return gen.AdminSearchProjectsCursor200JSONResponse(out), nil
}

// scopes converts the scope of a scoped search.
func scopes(s gen.ProjectScope) []project.Scope {
	var out []project.Scope
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out = append(out, project.DomainScope(entity.NewID[entity.DomainKind](id)))
		}
	}
	if s.UserIds != nil {
		for _, id := range *s.UserIds {
			out = append(out, project.UserScope(entity.NewID[entity.UserKind](id)))
		}
	}
	if s.ResourceGroupIds != nil {
		for _, id := range *s.ResourceGroupIds {
			out = append(out, project.ResourceGroupScope(entity.NewID[entity.ResourceGroupKind](id)))
		}
	}
	if s.ContainerRegistryNamespaceIds != nil {
		for _, id := range *s.ContainerRegistryNamespaceIds {
			out = append(out, project.NamespaceScope(entity.NewID[entity.ContainerRegistryNamespaceKind](id)))
		}
	}
	return out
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

func (h *Handler) payload(ctx context.Context, res query.Partial[entity.ProjectID, project.Project]) (gen.PartialBulkProjectPayload, error) {
	succ, err := h.responses(ctx, res.Successes, false)
	if err != nil {
		return gen.PartialBulkProjectPayload{}, err
	}
	out := gen.PartialBulkProjectPayload{Successes: succ, Failed: make([]gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: projectapi.FailureMessage(f.Err)})
	}
	return out, nil
}

// page converts one page of a search.
func (h *Handler) page(ctx context.Context, res query.Result[project.Project]) (gen.ProjectPage, error) {
	items, err := h.responses(ctx, res.Items, true)
	if err != nil {
		return gen.ProjectPage{}, err
	}
	return gen.ProjectPage{Items: items, TotalCount: res.Total}, nil
}

// respond converts one project with its assignments. strict is as in responses.
func (h *Handler) respond(ctx context.Context, p project.Project, strict bool) (gen.Project, error) {
	out, err := h.responses(ctx, []project.Project{p}, strict)
	if err != nil {
		return gen.Project{}, err
	}
	return out[0], nil
}

// responses converts the projects with their resource group and storage group assignments,
// read with one query each for all the projects. A project whose assignments are not readable
// is an error when strict (a read) and has empty lists otherwise (a write has done its work).
func (h *Handler) responses(ctx context.Context, projects []project.Project, strict bool) ([]gen.Project, error) {
	out := make([]gen.Project, len(projects))
	if len(projects) == 0 {
		return out, nil
	}
	ids := make([]entity.ProjectID, len(projects))
	for i, p := range projects {
		ids[i] = p.ID
	}
	resource, err := h.ops.ResourceGroupAssignmentLists(ctx, ids)
	if err != nil {
		return nil, err
	}
	storage, err := h.storage.ProjectAssignmentLists(ctx, ids)
	if err != nil {
		return nil, err
	}
	if strict {
		for _, f := range resource.Failed {
			return nil, f.Err
		}
		for _, f := range storage.Failed {
			return nil, f.Err
		}
	}
	resourceOf := make(map[entity.ProjectID][]gen.ProjectResourceGroupAssignment, len(ids))
	for _, l := range resource.Successes {
		items := make([]gen.ProjectResourceGroupAssignment, len(l.Items))
		for i, a := range l.Items {
			items[i] = gen.ProjectResourceGroupAssignment{
				ProjectId: a.ScopeID.UUID(), ResourceGroupId: a.ResourceGroupID.UUID(),
				ResourcePolicyId: optID(a.ResourcePolicyID), SessionProfileId: optID(a.SessionProfileID),
				CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
			}
		}
		resourceOf[l.ProjectID] = items
	}
	storageOf := make(map[entity.ProjectID][]gen.ProjectStorageGroupAssignment, len(ids))
	for _, l := range storage.Successes {
		items := make([]gen.ProjectStorageGroupAssignment, len(l.Items))
		for i, a := range l.Items {
			items[i] = gen.ProjectStorageGroupAssignment{
				ProjectId: a.ProjectID.UUID(), StorageGroupId: a.StorageGroupID.UUID(),
				StoragePolicyId: optID(a.StoragePolicyID), StorageProfileId: optID(a.StorageProfileID),
				CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
			}
		}
		storageOf[l.ProjectID] = items
	}
	for i, p := range projects {
		out[i] = response(p)
		out[i].ResourceGroupAssignments = nonNil(resourceOf[p.ID])
		out[i].StorageGroupAssignments = nonNil(storageOf[p.ID])
	}
	return out, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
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
		d, err := restfilter.Direction(projectapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[project.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

// globalFilter converts the filter of the admin search.
func globalFilter(f gen.AdminProjectFilter) (project.Filter, error) {
	out, err := baseFilter(f)
	if err != nil {
		return project.Filter{}, err
	}
	if err = relationFilters(&out, f); err != nil {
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
	out.Name, out.Description = restfilter.String((*restfilter.StringInput)(f.Name)), restfilter.String((*restfilter.StringInput)(f.Description))
	out.IntegrationName = restfilter.String((*restfilter.StringInput)(f.IntegrationName))
	out.EntityID, out.DomainID = restfilter.UUID((*restfilter.UUIDInput)(f.Id)), restfilter.UUID((*restfilter.UUIDInput)(f.DomainId))
	out.CreatorID = restfilter.UUID((*restfilter.UUIDInput)(f.CreatorId))
	out.ResourcePolicyID, out.StoragePolicyID = restfilter.UUID((*restfilter.UUIDInput)(f.ResourcePolicyId)), restfilter.UUID((*restfilter.UUIDInput)(f.StoragePolicyId))
	out.StorageProfileID, out.SessionProfileID = restfilter.UUID((*restfilter.UUIDInput)(f.StorageProfileId)), restfilter.UUID((*restfilter.UUIDInput)(f.SessionProfileId))
	if out.Type, err = restfilter.EnumFilter[gen.ProjectType, project.Kind](projectapi.InvalidFilter, (*restfilter.EnumInput[gen.ProjectType])(f.Type)); err != nil {
		return out, err
	}
	kindNames(out.Type)
	if out.State, err = restfilter.EnumFilter[gen.ProjectState, lifecycle.State](projectapi.InvalidFilter, (*restfilter.EnumInput[gen.ProjectState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.ProjectDesiredState, lifecycle.DesiredState](projectapi.InvalidFilter, (*restfilter.EnumInput[gen.ProjectDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}

// storedKind changes the model_store of the enum to the model-store of project.Kind.
func storedKind(k project.Kind) project.Kind {
	return project.Kind(strings.ReplaceAll(string(k), "_", "-"))
}

// kindNames is storedKind for each value of a filter.
func kindNames(f *query.EnumFilter[project.Kind]) {
	if f == nil {
		return
	}
	if f.Equals != nil {
		v := storedKind(*f.Equals)
		f.Equals = &v
	}
	if f.NotEquals != nil {
		v := storedKind(*f.NotEquals)
		f.NotEquals = &v
	}
	for i := range f.In {
		f.In[i] = storedKind(f.In[i])
	}
	for i := range f.NotIn {
		f.NotIn[i] = storedKind(f.NotIn[i])
	}
}

// scopedFilter converts the filter of the scoped and the my search. It has the fields of the
// admin filter, so it is copied onto one and converted by globalFilter.
func scopedFilter(f gen.ScopedProjectFilter) (project.Filter, error) {
	return globalFilter(adminOfScoped(f))
}

func adminOfScoped(f gen.ScopedProjectFilter) gen.AdminProjectFilter {
	out := gen.AdminProjectFilter{
		ContainerRegistries: f.ContainerRegistries,
		CreatedAt:           f.CreatedAt,
		CreatorId:           f.CreatorId,
		Description:         f.Description,
		DesiredState:        f.DesiredState,
		Domain:              f.Domain,
		DomainId:            f.DomainId,
		Id:                  f.Id,
		IntegrationName:     f.IntegrationName,
		Labels:              f.Labels,
		Name:                f.Name,
		ResourcePolicyId:    f.ResourcePolicyId,
		SessionProfileId:    f.SessionProfileId,
		State:               f.State,
		StoragePolicyId:     f.StoragePolicyId,
		StorageProfileId:    f.StorageProfileId,
		Type:                f.Type,
		UpdatedAt:           f.UpdatedAt,
		Users:               f.Users,
	}
	out.AND, out.OR, out.NOT = adminOfScopedList(f.AND), adminOfScopedList(f.OR), adminOfScopedList(f.NOT)
	return out
}

func adminOfScopedList(list *[]gen.ScopedProjectFilter) *[]gen.AdminProjectFilter {
	if list == nil {
		return nil
	}
	out := make([]gen.AdminProjectFilter, len(*list))
	for i, f := range *list {
		out[i] = adminOfScoped(f)
	}
	return &out
}
