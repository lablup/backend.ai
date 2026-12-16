package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// containerRegistryNamespaceTypeName is the GraphQL type name of a container registry
// namespace, the type name of its Relay id.
const containerRegistryNamespaceTypeName = "ContainerRegistryNamespace"

func containerRegistryNamespaceID(id uuid.UUID) entity.ContainerRegistryNamespaceID {
	return entity.NewID[entity.ContainerRegistryNamespaceKind](id)
}

func containerRegistryNamespaceNode(v registrynamespace.Namespace) *gen.ContainerRegistryNamespace {
	out := &gen.ContainerRegistryNamespace{
		ID:               compat.EncodeID(containerRegistryNamespaceTypeName, v.ID),
		EntityID:         v.ID.UUID(),
		RegistryID:       v.RegistryID.UUID(),
		Namespace:        v.Namespace,
		Settings:         v.Settings.JSON(),
		HasWebhookSecret: v.HasWebhookSecret,
		IsGlobal:         v.IsGlobal,
		State:            gen.ContainerRegistryNamespaceState(strings.ToUpper(string(v.State))),
		CreatedAt:        v.CreatedAt,
		UpdatedAt:        v.UpdatedAt,
	}
	if v.DesiredState != lifecycle.NoRequest {
		s := gen.ContainerRegistryNamespaceDesiredState(strings.ToUpper(string(v.DesiredState)))
		out.DesiredState = &s
	}
	return out
}

func containerRegistryNamespaceUpdateInput(in gen.UpdateContainerRegistryNamespaceInput) (registrynamespace.UpdateInput, error) {
	var out registrynamespace.UpdateInput
	if in.Namespace != nil {
		out.Namespace = patch.Set(*in.Namespace)
	}
	if in.Settings != nil {
		s, err := settingsOf(registrynamespace.Type(), errcode.Update, in.Settings)
		if err != nil {
			return out, err
		}
		out.Settings = patch.Set(s)
	}
	return out, nil
}

func containerRegistryNamespaceOrders(keys []*gen.ContainerRegistryNamespaceOrderBy) []query.Order[registrynamespace.OrderField] {
	out := make([]query.Order[registrynamespace.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field registrynamespace.OrderField
			dir   *gen.OrderDirection
		}{
			{registrynamespace.OrderCreatedAt, k.CreatedAt}, {registrynamespace.OrderUpdatedAt, k.UpdatedAt},
			{registrynamespace.OrderNamespace, k.Namespace}, {registrynamespace.OrderIsGlobal, k.IsGlobal},
		} {
			if e.dir != nil {
				out = append(out, query.Order[registrynamespace.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// adminContainerRegistryNamespaceFilter converts the filter of the search.
func adminContainerRegistryNamespaceFilter(f gen.AdminContainerRegistryNamespaceFilter) (registrynamespace.Filter, error) {
	var out registrynamespace.Filter
	var err error
	if out.Images, err = namespaceImageRelation(f.Images); err != nil {
		return out, err
	}
	out.Projects = namespaceProjectRelation(f.Projects)
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.Namespace = stringFilter(f.Namespace)
	out.EntityID, out.RegistryID = uuidFilter(f.EntityID), uuidFilter(f.RegistryID)
	out.HasWebhookSecret, out.IsGlobal = f.HasWebhookSecret, f.IsGlobal
	if s := f.State; s != nil {
		out.State = enumFilter[gen.ContainerRegistryNamespaceState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.ContainerRegistryNamespaceDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	if out.And, err = nestedContainerRegistryNamespaceFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedContainerRegistryNamespaceFilters(f.Or); err != nil {
		return out, err
	}
	if out.Not, err = nestedContainerRegistryNamespaceFilters(f.Not); err != nil {
		return out, err
	}
	return out, nil
}

func nestedContainerRegistryNamespaceFilters(list []*gen.AdminContainerRegistryNamespaceFilter) ([]registrynamespace.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]registrynamespace.Filter, len(list))
	for i, f := range list {
		c, err := adminContainerRegistryNamespaceFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// containerRegistryNamespaceGroups returns the group fields a request sets, in the fixed
// order registryId, state. A group by isGlobal is not supported.
func containerRegistryNamespaceGroups(g *gen.ContainerRegistryNamespaceGroupBy) ([]query.Group[registrynamespace.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	if g.IsGlobal != nil {
		return nil, registryapi.NamespaceInvalidFilter("a group by isGlobal is not supported")
	}
	var out []query.Group[registrynamespace.GroupField]
	if g.RegistryID != nil {
		out = append(out, query.Group[registrynamespace.GroupField]{Field: registrynamespace.GroupRegistryID})
	}
	if g.State != nil {
		if g.State.IncludeEmpty != nil && *g.State.IncludeEmpty {
			return nil, registryapi.NamespaceInvalidFilter(registryapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[registrynamespace.GroupField]{Field: registrynamespace.GroupState})
	}
	return out, nil
}

func containerRegistryNamespaceAggregateOrders(keys []*gen.ContainerRegistryNamespaceAggregateOrderBy) ([]query.Order[registrynamespace.AggregatePart], error) {
	out := make([]query.Order[registrynamespace.AggregatePart], 0, len(keys))
	for _, k := range keys {
		if k.IsGlobal != nil {
			return nil, registryapi.NamespaceInvalidFilter("an order by isGlobal is not supported")
		}
		for _, e := range []struct {
			part registrynamespace.AggregatePart
			dir  *gen.OrderDirection
		}{
			{registrynamespace.PartRegistryID, k.RegistryID}, {registrynamespace.PartState, k.State}, {registrynamespace.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[registrynamespace.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out, nil
}

func containerRegistryNamespaceAggregate(groups []query.Group[registrynamespace.GroupField], res query.AggregateResult) *gen.ContainerRegistryNamespaceAggregate {
	out := &gen.ContainerRegistryNamespaceAggregate{
		Total:  &gen.ContainerRegistryNamespaceAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ContainerRegistryNamespaceAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := &gen.ContainerRegistryNamespaceGroupKey{}
		for i, f := range groups {
			switch f.Field {
			case registrynamespace.GroupRegistryID:
				key.RegistryID = g.Keys[i].UUID
			case registrynamespace.GroupState:
				if t := g.Keys[i].Text; t != nil {
					s := gen.ContainerRegistryNamespaceState(strings.ToUpper(*t))
					key.State = &s
				}
			}
		}
		out.Groups = append(out.Groups, &gen.ContainerRegistryNamespaceAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

// containerRegistryNamespaceNodes is the batch function of the ContainerRegistryNamespace
// loader: one bulk get of the namespaces of keys, one node per key. A namespace that is
// missing or unreadable is a nil node and no error.
func (r *Resolver) containerRegistryNamespaceNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ContainerRegistryNamespaceID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, containerRegistryNamespaceID(k.First))
		}
	}
	if len(want) == 0 || r.ContainerRegistryNamespaces == nil {
		return out, nil
	}
	res, err := r.ContainerRegistryNamespaces.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ContainerRegistryNamespace, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = containerRegistryNamespaceNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// plainContainerRegistryNamespaceFilter converts the filter of the namespaces under a server,
// which has the conditions of the global filter that name no relation.
func plainContainerRegistryNamespaceFilter(f gen.ContainerRegistryNamespaceFilter) (registrynamespace.Filter, error) {
	return adminContainerRegistryNamespaceFilter(gen.AdminContainerRegistryNamespaceFilter{
		EntityID: f.EntityID, RegistryID: f.RegistryID, Namespace: f.Namespace, HasWebhookSecret: f.HasWebhookSecret,
		IsGlobal: f.IsGlobal, DesiredState: f.DesiredState, State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
}

// scopedContainerRegistryNamespaceFilter converts the filter of the scoped search, which has
// the conditions of the global filter.
func scopedContainerRegistryNamespaceFilter(f gen.ScopedContainerRegistryNamespaceFilter) (registrynamespace.Filter, error) {
	return adminContainerRegistryNamespaceFilter(*adminFromScopedNamespaceFilter(&f))
}

func adminFromScopedNamespaceFilter(f *gen.ScopedContainerRegistryNamespaceFilter) *gen.AdminContainerRegistryNamespaceFilter {
	if f == nil {
		return nil
	}
	list := func(in []*gen.ScopedContainerRegistryNamespaceFilter) []*gen.AdminContainerRegistryNamespaceFilter {
		if in == nil {
			return nil
		}
		out := make([]*gen.AdminContainerRegistryNamespaceFilter, len(in))
		for i, c := range in {
			out[i] = adminFromScopedNamespaceFilter(c)
		}
		return out
	}
	return &gen.AdminContainerRegistryNamespaceFilter{
		EntityID: f.EntityID, RegistryID: f.RegistryID, Namespace: f.Namespace, HasWebhookSecret: f.HasWebhookSecret,
		IsGlobal: f.IsGlobal, DesiredState: f.DesiredState, State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
		Images: f.Images, Projects: f.Projects, Labels: f.Labels,
		And: list(f.And), Or: list(f.Or), Not: list(f.Not),
	}
}

// containerRegistryNamespaceScopes converts the scope of the scoped search: the domains
// first, then the projects.
func containerRegistryNamespaceScopes(s gen.ContainerRegistryNamespaceScope) []registrynamespace.Scope {
	out := make([]registrynamespace.Scope, 0, len(s.DomainIds)+len(s.ProjectIds))
	for _, id := range s.DomainIds {
		out = append(out, registrynamespace.DomainScope(entity.NewID[entity.DomainKind](id)))
	}
	for _, id := range s.ProjectIds {
		out = append(out, registrynamespace.ProjectScope(entity.NewID[entity.ProjectKind](id)))
	}
	return out
}

func containerRegistryNamespacePage(res query.Result[registrynamespace.Namespace]) *gen.ContainerRegistryNamespacePage {
	out := &gen.ContainerRegistryNamespacePage{Items: make([]*gen.ContainerRegistryNamespace, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, containerRegistryNamespaceNode(v))
	}
	return out
}

// registryNamespaceList reads the page of the namespaces under one server.
func (r *Resolver) registryNamespaceList(ctx context.Context, registry uuid.UUID, filter *gen.ContainerRegistryNamespaceFilter, orderBy []*gen.ContainerRegistryNamespaceOrderBy, limit, offset *int) (*gen.ContainerRegistryNamespacePage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := registrynamespace.RegistryListInput{
		Registries:  []entity.ContainerRegistryID{containerRegistryID(registry)},
		SearchInput: registrynamespace.SearchInput{Order: containerRegistryNamespaceOrders(orderBy), Page: page, Skip: pageSkip(ctx)},
	}
	if filter != nil {
		if in.Filter, err = plainContainerRegistryNamespaceFilter(*filter); err != nil {
			return nil, err
		}
	}
	res, err := r.ContainerRegistryNamespaces.ListByRegistry(ctx, in)
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	if len(res.Successes) == 0 {
		return &gen.ContainerRegistryNamespacePage{Items: []*gen.ContainerRegistryNamespace{}}, nil
	}
	return containerRegistryNamespacePage(res.Successes[0].Page), nil
}

func namespaceImageRelation(f *gen.ImageRelationFilter) (*registrynamespace.ImageRelationFilter, error) {
	if f == nil {
		return nil, nil
	}
	out := &registrynamespace.ImageRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **registrynamespace.ImageFilter
		src *gen.ImageFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c := namespaceImageFilter(*m.src)
		*m.dst = &c
	}
	return out, nil
}

func namespaceImageFilter(f gen.ImageFilter) registrynamespace.ImageFilter {
	out := registrynamespace.ImageFilter{
		EntityID: uuidFilter(f.EntityID), NamespaceID: uuidFilter(f.NamespaceID), CreatorID: uuidFilter(f.CreatorID),
		Name: stringFilter(f.Name), RegistryHost: stringFilter(f.RegistryHost), Project: stringFilter(f.Project),
		Image: stringFilter(f.Image), Tag: stringFilter(f.Tag), Architecture: stringFilter(f.Architecture),
		ConfigDigest: stringFilter(f.ConfigDigest), Accelerators: stringFilter(f.Accelerators),
		IsLocal: f.IsLocal, Customized: f.Customized,
		LastUsedAt: timeFilter(f.LastUsedAt), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if s := f.Type; s != nil {
		out.Type = enumFilter[gen.ImageType, registrynamespace.ImageType](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.ImageState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.ImageDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

func namespaceProjectRelation(f *gen.ProjectContainerRegistryRelationFilter) *registrynamespace.ProjectRelationFilter {
	if f == nil {
		return nil
	}
	out := &registrynamespace.ProjectRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **registrynamespace.ProjectFilter
		src *gen.ProjectContainerRegistryFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		*m.dst = &registrynamespace.ProjectFilter{
			ProjectID: uuidFilter(m.src.ProjectID), NamespaceID: uuidFilter(m.src.NamespaceID), IsDefault: m.src.IsDefault,
		}
	}
	return out
}
