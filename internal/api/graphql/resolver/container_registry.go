package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// containerRegistryTypeName is the GraphQL type name of a container registry server, the
// type name of its Relay id.
const containerRegistryTypeName = "ContainerRegistry"

func containerRegistryID(id uuid.UUID) entity.ContainerRegistryID {
	return entity.NewID[entity.ContainerRegistryKind](id)
}

func containerRegistryNode(v containerregistry.Registry) *gen.ContainerRegistry {
	out := &gen.ContainerRegistry{
		ID:           compat.EncodeID(containerRegistryTypeName, v.ID),
		EntityID:     v.ID.UUID(),
		RegistryName: v.RegistryName,
		URL:          v.URL,
		SslVerify:    v.SslVerify,
		Type:         v.Type,
		Settings:     v.Settings.JSON(),
		State:        gen.ContainerRegistryState(strings.ToUpper(string(v.State))),
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
	if v.DesiredState != lifecycle.NoRequest {
		s := gen.ContainerRegistryDesiredState(strings.ToUpper(string(v.DesiredState)))
		out.DesiredState = &s
	}
	return out
}

// settingsOf converts the settings of an input. An input with none has `{}`.
func settingsOf(t entity.Type, op errcode.Operation, v any) (entityext.Settings, error) {
	if v == nil {
		return entityext.Settings{}, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return entityext.Settings{}, errcode.NewEntity(t, op, errcode.InvalidInput).WithMsg("settings is not valid JSON")
	}
	return registryapi.ParseSettings(t, op, raw)
}

// containerRegistryUpdateInput converts an update input: a field left out is omitted.
func containerRegistryUpdateInput(in gen.UpdateContainerRegistryInput) (containerregistry.UpdateInput, error) {
	var out containerregistry.UpdateInput
	if in.RegistryName != nil {
		out.RegistryName = patch.Set(*in.RegistryName)
	}
	if in.URL != nil {
		out.URL = patch.Set(*in.URL)
	}
	if in.SslVerify != nil {
		out.SslVerify = patch.Set(*in.SslVerify)
	}
	if in.Settings != nil {
		s, err := settingsOf(containerregistry.Type(), errcode.Update, in.Settings)
		if err != nil {
			return out, err
		}
		out.Settings = patch.Set(s)
	}
	return out, nil
}

func containerRegistryOrders(keys []*gen.ContainerRegistryOrderBy) []query.Order[containerregistry.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[containerregistry.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field containerregistry.OrderField
			dir   *gen.OrderDirection
		}{
			{containerregistry.OrderCreatedAt, k.CreatedAt}, {containerregistry.OrderUpdatedAt, k.UpdatedAt},
			{containerregistry.OrderRegistryName, k.RegistryName}, {containerregistry.OrderURL, k.URL},
			{containerregistry.OrderType, k.Type},
		} {
			if e.dir != nil {
				out = append(out, query.Order[containerregistry.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// adminContainerRegistryFilter converts the filter of the search.
func adminContainerRegistryFilter(f gen.AdminContainerRegistryFilter) (containerregistry.Filter, error) {
	var out containerregistry.Filter
	var err error
	if f.Settings != nil {
		raw, err := json.Marshal(f.Settings)
		if err != nil {
			return out, registryapi.InvalidFilter("settings of a filter is not valid JSON")
		}
		if out.Settings, err = registryapi.SettingsConds(raw); err != nil {
			return out, err
		}
	}
	out.Namespaces = containerRegistryNamespaceRelation(f.Namespaces)
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.RegistryName = stringFilter(f.RegistryName)
	out.URL = stringFilter(f.URL)
	out.Type = stringFilter(f.Type)
	out.EntityID = uuidFilter(f.EntityID)
	out.SslVerify = f.SslVerify
	if s := f.State; s != nil {
		out.State = enumFilter[gen.ContainerRegistryState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.ContainerRegistryDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	if out.And, err = nestedContainerRegistryFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedContainerRegistryFilters(f.Or); err != nil {
		return out, err
	}
	if out.Not, err = nestedContainerRegistryFilters(f.Not); err != nil {
		return out, err
	}
	return out, nil
}

func nestedContainerRegistryFilters(list []*gen.AdminContainerRegistryFilter) ([]containerregistry.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]containerregistry.Filter, len(list))
	for i, f := range list {
		c, err := adminContainerRegistryFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// containerRegistryGroups returns the group fields a request sets, in the fixed order type, state.
func containerRegistryGroups(g *gen.ContainerRegistryGroupBy) ([]query.Group[containerregistry.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[containerregistry.GroupField]
	if g.Type != nil {
		out = append(out, query.Group[containerregistry.GroupField]{Field: containerregistry.GroupType})
	}
	if g.State != nil {
		if g.State.IncludeEmpty != nil && *g.State.IncludeEmpty {
			return nil, registryapi.InvalidFilter(registryapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[containerregistry.GroupField]{Field: containerregistry.GroupState})
	}
	return out, nil
}

func containerRegistryAggregateOrders(keys []*gen.ContainerRegistryAggregateOrderBy) []query.Order[containerregistry.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[containerregistry.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part containerregistry.AggregatePart
			dir  *gen.OrderDirection
		}{
			{containerregistry.PartType, k.Type}, {containerregistry.PartState, k.State}, {containerregistry.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[containerregistry.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func containerRegistryAggregate(groups []query.Group[containerregistry.GroupField], res query.AggregateResult) *gen.ContainerRegistryAggregate {
	out := &gen.ContainerRegistryAggregate{
		Total:  &gen.ContainerRegistryAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ContainerRegistryAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := &gen.ContainerRegistryGroupKey{}
		for i, f := range groups {
			switch f.Field {
			case containerregistry.GroupType:
				key.Type = g.Keys[i].Text
			case containerregistry.GroupState:
				if t := g.Keys[i].Text; t != nil {
					s := gen.ContainerRegistryState(strings.ToUpper(*t))
					key.State = &s
				}
			}
		}
		out.Groups = append(out.Groups, &gen.ContainerRegistryAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

// containerRegistryNodes is the batch function of the ContainerRegistry loader: one bulk get
// of the servers of keys, one node per key. A server that is missing or unreadable is a nil
// node and no error.
func (r *Resolver) containerRegistryNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ContainerRegistryID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, containerRegistryID(k.First))
		}
	}
	if len(want) == 0 || r.ContainerRegistries == nil {
		return out, nil
	}
	res, err := r.ContainerRegistries.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ContainerRegistry, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = containerRegistryNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

func containerRegistryNamespaceRelation(f *gen.ContainerRegistryNamespaceRelationFilter) *containerregistry.NamespaceRelationFilter {
	if f == nil {
		return nil
	}
	out := &containerregistry.NamespaceRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **containerregistry.NamespaceFilter
		src *gen.ContainerRegistryNamespaceFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c := containerregistry.NamespaceFilter{
			EntityID: uuidFilter(m.src.EntityID), RegistryID: uuidFilter(m.src.RegistryID), Namespace: stringFilter(m.src.Namespace),
			HasWebhookSecret: m.src.HasWebhookSecret, IsGlobal: m.src.IsGlobal,
			CreatedAt: timeFilter(m.src.CreatedAt), UpdatedAt: timeFilter(m.src.UpdatedAt),
		}
		if st := m.src.State; st != nil {
			c.State = enumFilter[gen.ContainerRegistryNamespaceState, lifecycle.State](st.Equals, st.NotEquals, st.In, st.NotIn)
		}
		if st := m.src.DesiredState; st != nil {
			c.DesiredState = enumFilter[gen.ContainerRegistryNamespaceDesiredState, lifecycle.DesiredState](st.Equals, st.NotEquals, st.In, st.NotIn)
		}
		*m.dst = &c
	}
	return out
}
