package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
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
		ID:               compat.EncodeID(projectTypeName, p.ID),
		EntityID:         p.ID.UUID(),
		Name:             p.Name,
		Description:      p.Description,
		IntegrationName:  p.IntegrationName,
		Type:             projectKindName(p.Type),
		DomainID:         p.DomainID.UUID(),
		ResourcePolicyID: uuidPtr(p.ResourcePolicyID),
		StoragePolicyID:  uuidPtr(p.StoragePolicyID),
		StorageProfileID: uuidPtr(p.StorageProfileID),
		SessionProfileID: uuidPtr(p.SessionProfileID),
		CreatorID:        uuidPtr(p.CreatorID),
		State:            gen.ProjectState(strings.ToUpper(string(p.State))),
		CreatedAt:        p.CreatedAt,
		UpdatedAt:        p.UpdatedAt,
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
	var kind *project.Kind
	if in.Type != nil {
		k := storedKind(project.Kind(strings.ToLower(string(*in.Type))))
		kind = &k
	}
	return project.CreateInput{
		Type:             kind,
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
	if keys == nil {
		return nil
	}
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

// projectFilterFields are the fields the admin, the scoped and the nested project filters
// share.
type projectFilterFields struct {
	EntityID, DomainID, ResourcePolicyID, StoragePolicyID, StorageProfileID, SessionProfileID, CreatorID *gen.UUIDFilter
	Name, Description, IntegrationName                                                                   *gen.StringFilter
	Type                                                                                                 *gen.ProjectTypeEnumFilter
	State                                                                                                *gen.ProjectStateEnumFilter
	DesiredState                                                                                         *gen.ProjectDesiredStateEnumFilter
	CreatedAt, UpdatedAt                                                                                 *gen.DateTimeFilter
}

// projectFieldsFilter converts the shared fields of a project filter.
func projectFieldsFilter(f projectFilterFields) project.Filter {
	var out project.Filter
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
	return out
}

// projectRelationFilters sets the relation filters of a project filter on out.
func projectRelationFilters(out *project.Filter, domain *gen.DomainRelationFilter, users *gen.UserRelationFilter, registries *gen.ProjectContainerRegistryRelationFilter, labels *gen.EntityLabelRelationFilter) error {
	var err error
	if r := domain; r != nil {
		if out.Domain, err = deploymentRelation(r.Some, r.Every, r.None, r.Exists, func(v gen.DomainFilter) (project.DomainFilter, error) {
			state, desired := domainEnumFilters(v)
			return project.DomainFilter{
				EntityID: uuidFilter(v.EntityID), Name: stringFilter(v.Name), Description: stringFilter(v.Description),
				State: state, DesiredState: desired, CreatedAt: timeFilter(v.CreatedAt), UpdatedAt: timeFilter(v.UpdatedAt),
			}, nil
		}); err != nil {
			return err
		}
	}
	if r := users; r != nil {
		if out.Users, err = deploymentRelation(r.Some, r.Every, r.None, r.Exists, func(v gen.UserFilter) (project.UserFilter, error) {
			return projectUserFilter(v), nil
		}); err != nil {
			return err
		}
	}
	if r := registries; r != nil {
		if out.ContainerRegistries, err = deploymentRelation(r.Some, r.Every, r.None, r.Exists, func(v gen.ProjectContainerRegistryFilter) (project.RegistryFilter, error) {
			return project.RegistryFilter{ProjectID: uuidFilter(v.ProjectID), NamespaceID: uuidFilter(v.NamespaceID), IsDefault: v.IsDefault}, nil
		}); err != nil {
			return err
		}
	}
	out.Labels = entityLabelRelationFilter(labels)
	return nil
}

// projectUserFilter converts the filter of a user of a project.
func projectUserFilter(v gen.UserFilter) project.UserFilter {
	enums := userEnumFilters(v)
	return project.UserFilter{
		EntityID: uuidFilter(v.EntityID), Username: stringFilter(v.Username), Email: stringFilter(v.Email), FullName: stringFilter(v.FullName),
		Description: stringFilter(v.Description), IntegrationName: stringFilter(v.IntegrationName), DomainID: uuidFilter(v.DomainID),
		ResourcePolicyID: uuidFilter(v.ResourcePolicyID), StoragePolicyID: uuidFilter(v.StoragePolicyID),
		StorageProfileID: uuidFilter(v.StorageProfileID), SessionProfileID: uuidFilter(v.SessionProfileID),
		Role: enums.Role, State: enums.State, DesiredState: enums.Desired,
		IsActive: v.IsActive, EmailVerified: v.EmailVerified, NeedPasswordChange: v.NeedPasswordChange, TOTPActivated: v.TotpActivated,
		TOTPActivatedAt: timeFilter(v.TotpActivatedAt), ContainerUID: intFilter(v.ContainerUID), ContainerMainGid: intFilter(v.ContainerMainGid),
		CreatedAt: timeFilter(v.CreatedAt), UpdatedAt: timeFilter(v.UpdatedAt),
	}
}

// domainEnumFilters converts the state filters of a domain filter.
func domainEnumFilters(v gen.DomainFilter) (state *query.EnumFilter[lifecycle.State], desired *query.EnumFilter[lifecycle.DesiredState]) {
	if s := v.State; s != nil {
		state = enumFilter[gen.DomainState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := v.DesiredState; s != nil {
		desired = enumFilter[gen.DomainDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return state, desired
}

// userEnums are the enum filters of a user filter. Role is the string of the user role.
type userEnums struct {
	Role    *query.EnumFilter[string]
	State   *query.EnumFilter[lifecycle.State]
	Desired *query.EnumFilter[lifecycle.DesiredState]
}

// userEnumFilters converts the enum filters of a user filter.
func userEnumFilters(v gen.UserFilter) userEnums {
	var out userEnums
	if s := v.Role; s != nil {
		out.Role = enumFilter[gen.UserRole, string](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := v.State; s != nil {
		out.State = enumFilter[gen.UserState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := v.DesiredState; s != nil {
		out.Desired = enumFilter[gen.UserDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

// globalProjectFilter converts the filter of the admin search.
func globalProjectFilter(f gen.AdminProjectFilter) (project.Filter, error) {
	out := projectFieldsFilter(projectFilterFields{
		f.EntityID, f.DomainID, f.ResourcePolicyID, f.StoragePolicyID, f.StorageProfileID, f.SessionProfileID, f.CreatorID,
		f.Name, f.Description, f.IntegrationName, f.Type, f.State, f.DesiredState, f.CreatedAt, f.UpdatedAt,
	})
	if err := projectRelationFilters(&out, f.Domain, f.Users, f.ContainerRegistries, f.Labels); err != nil {
		return project.Filter{}, err
	}
	var err error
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

// scopedProjectFilter converts the filter of the scoped and the my search.
func scopedProjectFilter(f gen.ScopedProjectFilter) (project.Filter, error) {
	out := projectFieldsFilter(projectFilterFields{
		f.EntityID, f.DomainID, f.ResourcePolicyID, f.StoragePolicyID, f.StorageProfileID, f.SessionProfileID, f.CreatorID,
		f.Name, f.Description, f.IntegrationName, f.Type, f.State, f.DesiredState, f.CreatedAt, f.UpdatedAt,
	})
	if err := projectRelationFilters(&out, f.Domain, f.Users, f.ContainerRegistries, f.Labels); err != nil {
		return project.Filter{}, err
	}
	for _, n := range []struct {
		dst  *[]project.Filter
		list []*gen.ScopedProjectFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		for _, c := range n.list {
			conv, err := scopedProjectFilter(*c)
			if err != nil {
				return project.Filter{}, err
			}
			*n.dst = append(*n.dst, conv)
		}
	}
	return out, nil
}

// baseProjectFilter converts the filter of the projects under a parent (User.projects).
func baseProjectFilter(f gen.ProjectFilter) project.Filter {
	return projectFieldsFilter(projectFilterFields{
		f.EntityID, f.DomainID, f.ResourcePolicyID, f.StoragePolicyID, f.StorageProfileID, f.SessionProfileID, f.CreatorID,
		f.Name, f.Description, f.IntegrationName, f.Type, f.State, f.DesiredState, f.CreatedAt, f.UpdatedAt,
	})
}

// projectScopes turns a scope argument into the scopes of a search.
func projectScopes(s gen.ProjectScope) []project.Scope {
	var out []project.Scope
	for _, id := range s.DomainIds {
		out = append(out, project.DomainScope(entity.NewID[entity.DomainKind](id)))
	}
	for _, id := range s.UserIds {
		out = append(out, project.UserScope(userID(id)))
	}
	for _, id := range s.ResourceGroupIds {
		out = append(out, project.ResourceGroupScope(resourceGroupID(id)))
	}
	for _, id := range s.ContainerRegistryNamespaceIds {
		out = append(out, project.NamespaceScope(entity.NewID[entity.ContainerRegistryNamespaceKind](id)))
	}
	return out
}

// projectGroups returns the group fields a request sets, in the fixed order of the fields.
func projectGroups(g *gen.ProjectGroupBy) ([]query.Group[project.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[project.GroupField]
	add := func(f project.GroupField) { out = append(out, query.Group[project.GroupField]{Field: f}) }
	if g.DomainID != nil {
		add(project.GroupDomain)
	}
	for _, e := range []struct {
		field project.GroupField
		group *gen.EnumGroup
	}{{project.GroupType, g.Type}, {project.GroupState, g.State}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, projectapi.InvalidFilter("includeEmpty of a group is not supported")
		}
		add(e.field)
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[project.GroupField]{Field: project.GroupCreatedAt, Interval: &interval, Timezone: &tz})
	}
	return out, nil
}

func projectAggregateOrders(keys []*gen.ProjectAggregateOrderBy) []query.Order[project.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[project.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part project.AggregatePart
			dir  *gen.OrderDirection
		}{
			{project.PartDomain, k.DomainID}, {project.PartType, k.Type}, {project.PartState, k.State},
			{project.PartCreatedAt, k.CreatedAt}, {project.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[project.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func projectAggregate(groups []query.Group[project.GroupField], res query.AggregateResult) *gen.ProjectAggregate {
	out := &gen.ProjectAggregate{Total: &gen.ProjectAggregateValues{Count: res.Total.Count}, Groups: make([]*gen.ProjectAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		key := &gen.ProjectGroupKey{}
		for i, f := range groups {
			k := g.Keys[i]
			switch f.Field {
			case project.GroupDomain:
				key.DomainID = k.UUID
			case project.GroupType:
				if k.Text != nil {
					t := projectKindName(project.Kind(*k.Text))
					key.Type = &t
				}
			case project.GroupState:
				if k.Text != nil {
					s := gen.ProjectState(strings.ToUpper(*k.Text))
					key.State = &s
				}
			case project.GroupCreatedAt:
				key.CreatedAt = k.Time
			}
		}
		out.Groups = append(out.Groups, &gen.ProjectAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func projectConnection(p project.CursorPage, skip query.Skip) *gen.ProjectConnection {
	out := &gen.ProjectConnection{Edges: make([]*gen.ProjectEdge, 0, len(p.Items)), PageInfo: &gen.PageInfo{HasNextPage: p.HasNext}}
	for _, it := range p.Items {
		edge := &gen.ProjectEdge{Cursor: it.Cursor}
		if !skip.Items {
			edge.Node = projectNode(it.Project)
		}
		out.Edges = append(out.Edges, edge)
	}
	if n := len(p.Items); n > 0 {
		out.PageInfo.StartCursor = &p.Items[0].Cursor
		out.PageInfo.EndCursor = &p.Items[n-1].Cursor
	}
	return out
}

// projectPage converts the result of a project search to a page.
func projectPage(res query.Result[project.Project]) *gen.ProjectPage {
	out := &gen.ProjectPage{Items: make([]*gen.Project, 0, len(res.Items)), TotalCount: res.Total}
	for _, p := range res.Items {
		out.Items = append(out.Items, projectNode(p))
	}
	return out
}

// projectSearchInput builds the input of a search under a parent or of a scoped search.
func projectSearchInput(ctx context.Context, filter project.Filter, orderBy []*gen.ProjectOrderBy, limit, offset *int) (project.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return project.SearchInput{}, err
	}
	in := project.SearchInput{Filter: filter, Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = projectOrders(orderBy)
	}
	return in, nil
}

// projectKindFilter converts a filter on the type of a project: MODEL_STORE is model-store.
func projectKindFilter(equals, notEquals *gen.ProjectType, in, notIn []gen.ProjectType) *query.EnumFilter[project.Kind] {
	f := enumFilter[gen.ProjectType, project.Kind](equals, notEquals, in, notIn)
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
	return f
}

// storedKind changes the model_store of a lower-cased enum value to the model-store of
// project.Kind.
func storedKind(k project.Kind) project.Kind {
	return project.Kind(strings.ReplaceAll(string(k), "_", "-"))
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
