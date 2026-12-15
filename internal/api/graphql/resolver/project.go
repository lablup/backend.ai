package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// projectResolvers is the part of the Resolver the Project resolvers read: its Ops and its node
// loader.
type projectResolvers struct {
	// Projects runs the operations of the project. It is set at the start of the manager.
	Projects projectapi.Ops
}

// UseProjects sets the Ops of the project.
func (r *Resolver) UseProjects(ops projectapi.Ops) { r.Projects = ops }

func (*projectResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[projectTypeName] = dataloadgen.NewLoader(r.projectNodes, opts...)
}

// projectTypeName is the GraphQL type name of a project, the type name of its Relay id.
const projectTypeName = "Project"

func projectID(id uuid.UUID) entity.ProjectID { return entity.NewID[entity.ProjectKind](id) }

func projectIDs(ids []uuid.UUID) []entity.ProjectID {
	out := make([]entity.ProjectID, len(ids))
	for i, id := range ids {
		out[i] = projectID(id)
	}
	return out
}

// projectKindName converts the type of a project to its GraphQL enum value.
func projectKindName(k project.Kind) gen.ProjectType {
	return gen.ProjectType(strings.ToUpper(strings.ReplaceAll(string(k), "-", "_")))
}

func projectNode(p project.Project) *gen.Project {
	out := &gen.Project{
		ID:                       compat.EncodeID(projectTypeName, p.ID),
		EntityID:                 p.ID.UUID(),
		Name:                     p.Name,
		Description:              p.Description,
		IntegrationName:          p.IntegrationName,
		Type:                     projectKindName(p.Type),
		DomainID:                 p.DomainID.UUID(),
		ResourcePolicyID:         uuidPtr(p.ResourcePolicyID),
		StoragePolicyID:          uuidPtr(p.StoragePolicyID),
		StorageProfileID:         uuidPtr(p.StorageProfileID),
		SessionProfileID:         uuidPtr(p.SessionProfileID),
		CreatorID:                uuidPtr(p.CreatorID),
		State:                    gen.ProjectState(strings.ToUpper(string(p.State))),
		CreatedAt:                p.CreatedAt,
		UpdatedAt:                p.UpdatedAt,
		ResourceGroupAssignments: []*gen.ProjectResourceGroupAssignment{},
		StorageGroupAssignments:  []*gen.ProjectStorageGroupAssignment{},
	}
	if p.DesiredState != lifecycle.NoRequest {
		s := gen.ProjectDesiredState(strings.ToUpper(string(p.DesiredState)))
		out.DesiredState = &s
	}
	return out
}

func projectPayload(res query.Partial[entity.ProjectID, project.Project]) *gen.PartialBulkProjectPayload {
	out := &gen.PartialBulkProjectPayload{
		Successes: make([]*gen.Project, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, p := range res.Successes {
		out.Successes = append(out.Successes, projectNode(p))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: projectapi.FailureMessage(f.Err)})
	}
	return out
}

func projectCreateInput(in gen.CreateProjectInput) project.CreateInput {
	return project.CreateInput{
		DomainID:         entity.NewID[entity.DomainKind](in.DomainID),
		Name:             in.Name,
		Description:      in.Description,
		IntegrationName:  in.IntegrationName,
		ResourcePolicyID: idPtr[entity.ResourcePolicyKind](in.ResourcePolicyID),
		StoragePolicyID:  idPtr[entity.StoragePolicyKind](in.StoragePolicyID),
		StorageProfileID: idPtr[entity.StorageProfileKind](in.StorageProfileID),
		SessionProfileID: idPtr[entity.SessionProfileKind](in.SessionProfileID),
	}
}

func projectUpdateInput(in gen.UpdateProjectInput) project.UpdateInput {
	return project.UpdateInput{
		Name:             setOf(in.Name),
		Description:      optionalString(in.Description.ValueOK()),
		IntegrationName:  optionalString(in.IntegrationName.ValueOK()),
		ResourcePolicyID: optionalID[entity.ResourcePolicyKind](in.ResourcePolicyID.ValueOK()),
		StoragePolicyID:  optionalID[entity.StoragePolicyKind](in.StoragePolicyID.ValueOK()),
		StorageProfileID: optionalID[entity.StorageProfileKind](in.StorageProfileID.ValueOK()),
		SessionProfileID: optionalID[entity.SessionProfileKind](in.SessionProfileID.ValueOK()),
	}
}

func projectOrders(keys []*gen.ProjectOrderBy) []query.Order[project.OrderField] {
	out := make([]query.Order[project.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[project.OrderField]{Field: project.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[project.OrderField]{Field: project.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[project.OrderField]{Field: project.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

// globalProjectFilter converts the filter of the admin search. The filters on the relations of
// a project have no counterpart in project.Filter, so a request that sets one is rejected
// rather than ignored.
func globalProjectFilter(f gen.AdminProjectFilter) (project.Filter, error) {
	if f.Domain != nil || f.Users != nil || f.ContainerRegistries != nil || f.Labels != nil {
		return project.Filter{}, projectapi.InvalidFilter("the filters on domain, users, containerRegistries and labels are not supported")
	}
	var out project.Filter
	var err error
	out.Name, out.Description, out.IntegrationName = stringFilter(f.Name), stringFilter(f.Description), stringFilter(f.IntegrationName)
	out.EntityID, out.DomainID, out.CreatorID = uuidFilter(f.EntityID), uuidFilter(f.DomainID), uuidFilter(f.CreatorID)
	out.ResourcePolicyID, out.StoragePolicyID = uuidFilter(f.ResourcePolicyID), uuidFilter(f.StoragePolicyID)
	out.StorageProfileID, out.SessionProfileID = uuidFilter(f.StorageProfileID), uuidFilter(f.SessionProfileID)
	if s := f.Type; s != nil {
		out.Type = projectKindFilter(s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.ProjectState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.ProjectDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	if out.And, err = nestedProjectFilters(f.And); err != nil {
		return project.Filter{}, err
	}
	if out.Or, err = nestedProjectFilters(f.Or); err != nil {
		return project.Filter{}, err
	}
	if out.Not, err = nestedProjectFilters(f.Not); err != nil {
		return project.Filter{}, err
	}
	return out, nil
}

// projectKindFilter converts a filter on the type of a project: MODEL_STORE is model-store.
func projectKindFilter(equals, notEquals *gen.ProjectType, in, notIn []gen.ProjectType) *query.EnumFilter[project.Kind] {
	f := enumFilter[gen.ProjectType, project.Kind](equals, notEquals, in, notIn)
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
	return f
}

func nestedProjectFilters(list []*gen.AdminProjectFilter) ([]project.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]project.Filter, len(list))
	for i, f := range list {
		c, err := globalProjectFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// projectNodes is the batch function of the Project loader: it reads the projects of keys in
// one bulk get and answers one node per key, in the order of keys. A project that is missing
// or unreadable, and a key that is not of a row, is a nil node and no error.
func (r *Resolver) projectNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ProjectID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, projectID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Projects.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Project, len(res.Successes))
	for _, p := range res.Successes {
		found[p.ID.UUID()] = projectNode(p)
	}
	for i, k := range keys {
		if p, ok := found[k.First]; ok && k.isRow() {
			out[i] = p
		}
	}
	return out, nil
}

func userUUIDs(ids []entity.UserID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}
