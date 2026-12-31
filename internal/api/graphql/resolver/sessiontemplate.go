package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// sessionTemplateResolvers is the part of the Resolver the SessionTemplate resolvers read: its
// Ops field and, in addNodeLoaders, its node loaders.
type sessionTemplateResolvers struct {
	// SessionTemplates runs the operations of the session template. UseSessionTemplates sets it.
	SessionTemplates sessiontemplateapi.Ops
}

// UseSessionTemplates sets the Ops of the session template.
func (r *Resolver) UseSessionTemplates(ops sessiontemplateapi.Ops) { r.SessionTemplates = ops }

func (*sessionTemplateResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[sessionTemplateTypeName] = dataloadgen.NewLoader(r.sessionTemplateNodes, opts...)
	nodes[sessionTemplateKernelGroupTypeName] = dataloadgen.NewLoader(r.sessionTemplateKernelGroupNodes, opts...)
}

// The GraphQL type names of the session template and of its kernel group, the type names of
// their Relay ids. The id of a kernel group is the pair of the template and the group.
const (
	sessionTemplateTypeName            = "SessionTemplate"
	sessionTemplateKernelGroupTypeName = "SessionTemplateKernelGroup"
	// The GraphQL type names of the agent and the virtual folder, whose node loaders the
	// resolvers of the template read when the entities add them.
	templateAgentType   = "Agent"
	templateVFolderType = "VFolder"
)

// templates returns the session template Ops, or the error of a resolver the app did not wire.
func (r *Resolver) templates() (sessiontemplateapi.Ops, error) {
	if r.SessionTemplates == nil {
		return nil, errcode.NewEntity(sessiontemplate.Type(), errcode.Read, errcode.NotImplemented).WithMsg("the session template Ops is not wired")
	}
	return r.SessionTemplates, nil
}

func sessionTemplateID(id uuid.UUID) entity.SessionTemplateID {
	return entity.NewID[entity.SessionTemplateKind](id)
}

func sessionTemplateIDs(ids []uuid.UUID) []entity.SessionTemplateID {
	out := make([]entity.SessionTemplateID, len(ids))
	for i, id := range ids {
		out[i] = sessionTemplateID(id)
	}
	return out
}

// templateEnum converts a stored value (single-node) to its GraphQL enum value (SINGLE_NODE).
func templateEnum[G ~string](v string) G {
	return G(strings.ToUpper(strings.ReplaceAll(v, "-", "_")))
}

// templateValue converts a GraphQL enum value (SINGLE_NODE) to the stored value (single-node).
func templateValue[G ~string](v G) string {
	return strings.ReplaceAll(strings.ToLower(string(v)), "_", "-")
}

// sessionTemplateNode converts a template. The user, the project, the domain, the resource
// group, the agents, the image of a group and the folder of a mount are the stubs that carry
// the id; their resolvers read the node of the id.
func sessionTemplateNode(t sessiontemplate.SessionTemplate) *gen.SessionTemplate {
	out := &gen.SessionTemplate{
		ID:                 compat.EncodeID(sessionTemplateTypeName, t.ID),
		EntityID:           t.ID.UUID(),
		Name:               t.Name,
		SessionType:        templateEnum[gen.SessionType](t.SessionType),
		ClusterMode:        templateEnum[gen.ClusterMode](t.ClusterMode),
		Tag:                t.Tag,
		State:              gen.SessionTemplateState(strings.ToUpper(string(t.State))),
		CreatedAt:          t.CreatedAt,
		UpdatedAt:          t.UpdatedAt,
		DeletedAt:          t.DeletedAt,
		User:               &gen.User{EntityID: t.UserID.UUID()},
		Domain:             &gen.Domain{EntityID: t.DomainID.UUID()},
		DesignatedAgents:   make([]*gen.Agent, len(t.AgentIDs)),
		DesignatedAgentIds: make([]uuid.UUID, len(t.AgentIDs)),
		KernelGroups:       make([]*gen.SessionTemplateKernelGroup, len(t.KernelGroups)),
	}
	if t.ProjectID != nil {
		out.Project = &gen.Project{EntityID: t.ProjectID.UUID()}
	}
	if t.ResourceGroupID != nil {
		out.ResourceGroup = &gen.ResourceGroup{EntityID: t.ResourceGroupID.UUID()}
	}
	for i, a := range t.AgentIDs {
		out.DesignatedAgents[i] = &gen.Agent{EntityID: a.UUID()}
		out.DesignatedAgentIds[i] = a.UUID()
	}
	for i, g := range t.KernelGroups {
		out.KernelGroups[i] = sessionTemplateKernelGroupNode(t.ID, g)
	}
	if t.IngressFrontends != nil {
		out.IngressFrontends = make([]*gen.SessionTemplateIngressFrontend, len(t.IngressFrontends))
		for i, f := range t.IngressFrontends {
			out.IngressFrontends[i] = &gen.SessionTemplateIngressFrontend{AppName: f.AppName}
			if f.GroupID != nil {
				out.IngressFrontends[i].IngressGatewayGroupID = new(f.GroupID.UUID())
			}
		}
	}
	return out
}

func sessionTemplateKernelGroupNode(template entity.SessionTemplateID, g sessiontemplate.KernelGroup) *gen.SessionTemplateKernelGroup {
	out := &gen.SessionTemplateKernelGroup{
		ID:              compat.EncodePairID(sessionTemplateKernelGroupTypeName, template.UUID(), g.ID),
		FieldID:         g.ID,
		Role:            g.Role,
		ReplicaCount:    int(g.ReplicaCount),
		StartupCommand:  g.StartupCommand,
		BootstrapScript: g.BootstrapScript,
		Environ:         make([]*gen.SessionTemplateEnviron, len(g.Environ)),
		ResourceSlots:   make([]*gen.SessionTemplateResourceSlot, len(g.ResourceSlots)),
		VfolderMounts:   make([]*gen.SessionTemplateVFolderMount, len(g.Mounts)),
	}
	if g.ImageID != nil {
		out.Image = &gen.Image{EntityID: g.ImageID.UUID()}
	}
	if g.Shmem != nil {
		out.Shmem = &gen.BinarySizeInfo{Expr: session.SizeBytes(*g.Shmem), Display: session.FormatSize(*g.Shmem)}
	}
	for i, e := range g.Environ {
		out.Environ[i] = &gen.SessionTemplateEnviron{Key: e.Key, Value: e.Value}
	}
	for i, s := range g.ResourceSlots {
		out.ResourceSlots[i] = &gen.SessionTemplateResourceSlot{SlotName: s.SlotName, Quantity: scalar.Decimal(s.Quantity)}
	}
	for i, m := range g.Mounts {
		out.VfolderMounts[i] = &gen.SessionTemplateVFolderMount{
			Subpath: m.Subpath, MountDestination: m.MountDestination, MountPermission: templateMountPermission(m.Permission),
			Vfolder: &gen.VFolder{EntityID: m.VFolderID.UUID()},
		}
	}
	return out
}

func templateMountPermission(p *string) *gen.VFolderMountPermission {
	if p == nil {
		return nil
	}
	v := gen.VFolderMountPermissionReadOnly
	if *p == "rw" {
		v = gen.VFolderMountPermissionReadWrite
	}
	return &v
}

func sessionTemplatePayload(res query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate]) *gen.PartialBulkSessionTemplatePayload {
	out := &gen.PartialBulkSessionTemplatePayload{
		Successes: make([]*gen.SessionTemplate, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, t := range res.Successes {
		out.Successes = append(out.Successes, sessionTemplateNode(t))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: sessiontemplateapi.FailureMessage(f.Err)})
	}
	return out
}

func sessionTemplatePage(res query.Result[sessiontemplate.SessionTemplate]) *gen.SessionTemplatePage {
	out := &gen.SessionTemplatePage{Items: make([]*gen.SessionTemplate, 0, len(res.Items)), TotalCount: res.Total}
	for _, t := range res.Items {
		out.Items = append(out.Items, sessionTemplateNode(t))
	}
	return out
}

func sessionTemplateCreateInput(in gen.CreateSessionTemplateInput) (sessiontemplate.CreateInput, error) {
	groups, err := sessionTemplateGroups(errcode.Create, in.KernelGroups)
	if err != nil {
		return sessiontemplate.CreateInput{}, err
	}
	return sessiontemplate.CreateInput{
		Name:            in.Name,
		UserID:          idPtr[entity.UserKind](in.UserID),
		ProjectID:       idPtr[entity.ProjectKind](in.ProjectID),
		SessionType:     templateValue(in.SessionType),
		ClusterMode:     templateValue(in.ClusterMode),
		Tag:             in.Tag,
		ResourceGroupID: idPtr[entity.ResourceGroupKind](in.ResourceGroupID),
		AgentIDs:        agentIDs(in.AgentIds),
		KernelGroups:    groups,

		IngressFrontends: templateFrontendInputs(in.IngressFrontends),
	}, nil
}

// templateFrontendInputs converts the ingress frontends of a template. A list left out stays
// nil, apart from an empty one.
func templateFrontendInputs(in []*gen.SessionTemplateIngressFrontendInput) []sessiontemplate.IngressFrontend {
	if in == nil {
		return nil
	}
	out := make([]sessiontemplate.IngressFrontend, len(in))
	for i, f := range in {
		id := entity.NewID[ingressgatewaygroupentity.Kind](f.IngressGatewayGroupID)
		out[i] = sessiontemplate.IngressFrontend{AppName: f.AppName, GroupID: &id}
	}
	return out
}

func sessionTemplateUpdateInput(in gen.UpdateSessionTemplateInput) (sessiontemplate.UpdateInput, error) {
	out := sessiontemplate.UpdateInput{
		Name:            in.Name,
		Tag:             optionalString(in.Tag.ValueOK()),
		ResourceGroupID: optionalID[entity.ResourceGroupKind](in.ResourceGroupID.ValueOK()),
		AgentIDs:        agentIDs(in.AgentIds),
		SetAgents:       in.AgentIds != nil,
	}
	if in.SessionType != nil {
		v := templateValue(*in.SessionType)
		out.SessionType = &v
	}
	if in.ClusterMode != nil {
		v := templateValue(*in.ClusterMode)
		out.ClusterMode = &v
	}
	if list, ok := in.IngressFrontends.ValueOK(); ok {
		if list == nil {
			out.IngressFrontends = patch.Null[[]sessiontemplate.IngressFrontend]()
		} else {
			out.IngressFrontends = patch.Set(templateFrontendInputs(list))
		}
	}
	if in.KernelGroups != nil {
		var err error
		if out.KernelGroups, err = sessionTemplateGroups(errcode.Update, in.KernelGroups); err != nil {
			return out, err
		}
	}
	return out, nil
}

func sessionTemplateGroups(op errcode.Operation, in []*gen.SessionTemplateKernelGroupInput) ([]sessiontemplate.KernelGroup, error) {
	out := make([]sessiontemplate.KernelGroup, len(in))
	for i, g := range in {
		kg := sessiontemplate.KernelGroup{
			Role: g.Role, ReplicaCount: int32(g.ReplicaCount), ImageID: idPtr[entity.ImageKind](g.ImageID),
			StartupCommand: g.StartupCommand, BootstrapScript: g.BootstrapScript,
		}
		if g.Shmem != nil {
			n, err := session.ParseSize(op, g.Shmem.Expr)
			if err != nil {
				return nil, err
			}
			kg.Shmem = &n
		}
		for _, e := range g.Environ {
			kg.Environ = append(kg.Environ, sessiontemplate.Environ{Key: e.Key, Value: e.Value})
		}
		for _, s := range g.ResourceSlots {
			kg.ResourceSlots = append(kg.ResourceSlots, sessiontemplate.Slot{SlotName: s.SlotName, Quantity: string(s.Quantity)})
		}
		for _, m := range g.VfolderMounts {
			mount, err := sessionTemplateMount(op, m)
			if err != nil {
				return nil, err
			}
			kg.Mounts = append(kg.Mounts, mount)
		}
		out[i] = kg
	}
	return out, nil
}

// sessionTemplateMount converts a mount of a template. A mount stores its destination, so the
// request names it; NONE mounts nothing and is refused.
func sessionTemplateMount(op errcode.Operation, m *gen.SessionTemplateVFolderMountInput) (sessiontemplate.Mount, error) {
	if m.MountDestination == nil {
		return sessiontemplate.Mount{}, sessiontemplateapi.InvalidInput(op, "a mount of a template names its mountDestination")
	}
	out := sessiontemplate.Mount{VFolderID: entity.NewID[entity.VFolderKind](m.VfolderID), MountDestination: *m.MountDestination}
	if m.Subpath != nil {
		out.Subpath = *m.Subpath
	}
	perm, err := mountPermission(m.MountPermission)
	if err != nil {
		return out, err
	}
	out.Permission = perm
	return out, nil
}

func sessionTemplateOrders(keys []*gen.SessionTemplateOrderBy) []query.Order[sessiontemplate.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[sessiontemplate.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[sessiontemplate.OrderField]{Field: sessiontemplate.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[sessiontemplate.OrderField]{Field: sessiontemplate.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[sessiontemplate.OrderField]{Field: sessiontemplate.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

// sessionTemplateSearchInput reads the page and the order arguments of a search.
func sessionTemplateSearchInput(ctx context.Context, orderBy []*gen.SessionTemplateOrderBy, limit, offset *int) (sessiontemplate.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return sessiontemplate.SearchInput{}, err
	}
	return sessiontemplate.SearchInput{Page: page, Skip: pageSkip(ctx), Order: sessionTemplateOrders(orderBy)}, nil
}

// sessionTemplateScopes converts the scope of a scoped search.
func sessionTemplateScopes(s gen.SessionTemplateScope) []sessiontemplate.Scope {
	out := make([]sessiontemplate.Scope, 0, len(s.DomainIds)+len(s.ProjectIds)+len(s.UserIds))
	for _, id := range s.DomainIds {
		out = append(out, sessiontemplate.DomainScope(entity.NewID[entity.DomainKind](id)))
	}
	for _, id := range s.ProjectIds {
		out = append(out, sessiontemplate.ProjectScope(entity.NewID[entity.ProjectKind](id)))
	}
	for _, id := range s.UserIds {
		out = append(out, sessiontemplate.UserScope(entity.NewID[entity.UserKind](id)))
	}
	return out
}

// sessionTemplateFields are the fields of the filters of the admin and the scoped search.
type sessionTemplateFields struct {
	EntityID    *gen.UUIDFilter
	Name        *gen.StringFilter
	SessionType *gen.SessionTypeEnumFilter
	ProjectID   *gen.UUIDFilter
	UserID      *gen.UUIDFilter
	State       *gen.SessionTemplateStateEnumFilter
	CreatedAt   *gen.DateTimeFilter
	UpdatedAt   *gen.DateTimeFilter

	Labels       *gen.EntityLabelRelationFilter
	KernelGroups *gen.SessionTemplateKernelGroupRelationFilter
}

func (f sessionTemplateFields) filter() (sessiontemplate.Filter, error) {
	out := sessiontemplate.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), ProjectID: uuidFilter(f.ProjectID), UserID: uuidFilter(f.UserID),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		Labels: entityLabelRelationFilter(f.Labels),
	}
	if k := f.KernelGroups; k != nil {
		rel, err := deploymentRelation(k.Some, k.Every, k.None, k.Exists, sessionTemplateKernelGroupFilter)
		if err != nil {
			return out, err
		}
		out.KernelGroups = rel
	}
	if s := f.SessionType; s != nil {
		e := enumFilter[gen.SessionType, string](s.Equals, s.NotEquals, s.In, s.NotIn)
		out.SessionType = &query.StringFilter{Equals: e.Equals, NotEquals: e.NotEquals, In: e.In, NotIn: e.NotIn}
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.SessionTemplateState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out, nil
}

// sessionTemplateKernelGroupFilter converts the filter of a kernel group of a template.
func sessionTemplateKernelGroupFilter(f gen.SessionTemplateKernelGroupFilter) (sessiontemplate.KernelGroupFilter, error) {
	return sessiontemplate.KernelGroupFilter{FieldID: uuidFilter(f.FieldID), Role: stringFilter(f.Role)}, nil
}

// adminSessionTemplateFilter converts the filter of the admin search.
func adminSessionTemplateFilter(f gen.AdminSessionTemplateFilter) (sessiontemplate.Filter, error) {
	out, err := sessionTemplateFields{
		EntityID: f.EntityID, Name: f.Name, SessionType: f.SessionType, ProjectID: f.ProjectID, UserID: f.UserID,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, Labels: f.Labels, KernelGroups: f.KernelGroups,
	}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nestedTemplateFilters(f.And, adminSessionTemplateFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedTemplateFilters(f.Or, adminSessionTemplateFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedTemplateFilters(f.Not, adminSessionTemplateFilter)
	return out, err
}

func scopedSessionTemplateFilter(f gen.ScopedSessionTemplateFilter) (sessiontemplate.Filter, error) {
	out, err := sessionTemplateFields{
		EntityID: f.EntityID, Name: f.Name, SessionType: f.SessionType, ProjectID: f.ProjectID, UserID: f.UserID,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, Labels: f.Labels, KernelGroups: f.KernelGroups,
	}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nestedTemplateFilters(f.And, scopedSessionTemplateFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedTemplateFilters(f.Or, scopedSessionTemplateFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedTemplateFilters(f.Not, scopedSessionTemplateFilter)
	return out, err
}

func nestedTemplateFilters[F any](list []*F, convert func(F) (sessiontemplate.Filter, error)) ([]sessiontemplate.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]sessiontemplate.Filter, len(list))
	for i, f := range list {
		c, err := convert(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// sessionTemplateNodes is the batch function of the SessionTemplate loader: one bulk get for
// the ids of keys. A template that is missing or unreadable, and a key that is not of a row, is
// a nil node and no error.
func (r *Resolver) sessionTemplateNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	found, err := r.readTemplates(ctx, keys)
	if err != nil {
		return nil, []error{err}
	}
	for i, k := range keys {
		if t, ok := found[k.First]; ok && k.isRow() {
			out[i] = sessionTemplateNode(t)
		}
	}
	return out, nil
}

// sessionTemplateKernelGroupNodes is the batch function of the SessionTemplateKernelGroup
// loader. The key is the pair of the template and the group; a group that is not in its
// template, or a template that cannot be read, is a nil node.
func (r *Resolver) sessionTemplateKernelGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	found, err := r.readTemplates(ctx, keys)
	if err != nil {
		return nil, []error{err}
	}
	for i, k := range keys {
		if k.isRow() {
			continue
		}
		t, ok := found[k.First]
		if !ok {
			continue
		}
		for _, g := range t.KernelGroups {
			if g.ID == k.Second {
				out[i] = sessionTemplateKernelGroupNode(t.ID, g)
			}
		}
	}
	return out, nil
}

// readTemplates reads the templates the keys name in one bulk get, by id.
func (r *Resolver) readTemplates(ctx context.Context, keys []nodeKey) (map[uuid.UUID]sessiontemplate.SessionTemplate, error) {
	seen := make(map[uuid.UUID]struct{}, len(keys))
	var want []entity.SessionTemplateID
	for _, k := range keys {
		if _, ok := seen[k.First]; !ok {
			seen[k.First] = struct{}{}
			want = append(want, sessionTemplateID(k.First))
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	ops, err := r.templates()
	if err != nil {
		return nil, err
	}
	res, err := ops.BulkGet(ctx, want)
	if err != nil {
		return nil, err
	}
	found := make(map[uuid.UUID]sessiontemplate.SessionTemplate, len(res.Successes))
	for _, t := range res.Successes {
		found[t.ID.UUID()] = t
	}
	return found, nil
}

// relatedTemplateNode reads the node of the type with the id through the loader of the request. A type
// with no loader is not implemented yet; a node that is missing or unreadable is nil.
func (r *Resolver) relatedTemplateNode(ctx context.Context, parent, field, typeName string, id uuid.UUID) (gen.Node, error) {
	l, ok := r.loadersOf(ctx).nodes[typeName]
	if !ok {
		return nil, notImplemented(parent, field, typeName)
	}
	return l.Load(ctx, nodeKey{First: id})
}

// relatedTemplateNodes reads the nodes of the type with the ids in one load. A node that is
// missing or unreadable is nil.
func (r *Resolver) relatedTemplateNodes(ctx context.Context, parent, field, typeName string, ids []uuid.UUID) ([]gen.Node, error) {
	l, ok := r.loadersOf(ctx).nodes[typeName]
	if !ok {
		return nil, notImplemented(parent, field, typeName)
	}
	keys := make([]nodeKey, len(ids))
	for i, id := range ids {
		keys[i] = nodeKey{First: id}
	}
	return l.LoadAll(ctx, keys)
}
