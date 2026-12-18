package resolver

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/artifactstorageapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// artifactStorageResolvers is the part of the Resolver the ArtifactStorage resolvers read: its
// Ops and its node loaders.
type artifactStorageResolvers struct {
	// ArtifactStorages runs the operations of the artifact storage.
	ArtifactStorages artifactstorageapi.Ops
}

// UseArtifactStorages sets the Ops of the artifact storage.
func (r *Resolver) UseArtifactStorages(ops artifactstorageapi.Ops) { r.ArtifactStorages = ops }

func (*artifactStorageResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[artifactStorageTypeName] = dataloadgen.NewLoader(r.artifactStorageNodes, opts...)
}

// artifactStorageTypeName is the GraphQL type name of an artifact storage, the type name of its
// Relay id.
const artifactStorageTypeName = "ArtifactStorage"

// artifactStorageCredentialNodeType is the GraphQL type name of the credential an artifact storage refers to.
const artifactStorageCredentialNodeType = "Credential"

func artifactStorageID(id uuid.UUID) entity.ArtifactStorageID {
	return entity.NewID[entity.ArtifactStorageKind](id)
}

func artifactStorageIDs(ids []uuid.UUID) []entity.ArtifactStorageID {
	out := make([]entity.ArtifactStorageID, len(ids))
	for i, id := range ids {
		out[i] = artifactStorageID(id)
	}
	return out
}

func artifactStorageNode(v artifactstorage.Storage) *gen.ArtifactStorage {
	out := &gen.ArtifactStorage{
		ID:               compat.EncodeID(artifactStorageTypeName, v.ID),
		EntityID:         v.ID.UUID(),
		Name:             v.Name,
		Type:             v.Type,
		Settings:         v.Settings.JSON(),
		StorageProxyName: v.StorageProxyName,
		IsDefault:        v.IsDefault,
		CreatedAt:        v.CreatedAt,
		UpdatedAt:        v.UpdatedAt,
	}
	if v.CredentialID != nil {
		id := v.CredentialID.UUID()
		out.CredentialID = &id
	}
	return out
}

func artifactStoragePage(res query.Result[artifactstorage.Storage]) *gen.ArtifactStoragePage {
	out := &gen.ArtifactStoragePage{Items: make([]*gen.ArtifactStorage, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, artifactStorageNode(v))
	}
	return out
}

func artifactStoragePayload(res query.Partial[entity.ArtifactStorageID, artifactstorage.Storage]) *gen.PartialBulkArtifactStoragePayload {
	out := &gen.PartialBulkArtifactStoragePayload{
		Successes: make([]*gen.ArtifactStorage, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, artifactStorageNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: artifactstorageapi.FailureMessage(f.Err)})
	}
	return out
}

// artifactStorageJSON converts a settings value of an input to JSON.
func artifactStorageJSON(op errcode.Operation, v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, errcode.NewEntity(artifactstorage.Type(), op, errcode.InvalidInput).WithMsg("settings is not valid JSON")
	}
	return raw, nil
}

// artifactStorageUpdateInput converts an update input. A field left out is omitted; a
// credential sent as null is detached.
func artifactStorageUpdateInput(in gen.UpdateArtifactStorageInput) (artifactstorage.UpdateInput, error) {
	var out artifactstorage.UpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if in.StorageProxyName != nil {
		out.StorageProxyName = patch.Set(*in.StorageProxyName)
	}
	if in.IsDefault != nil {
		out.IsDefault = patch.Set(*in.IsDefault)
	}
	if in.Settings != nil {
		raw, err := artifactStorageJSON(errcode.Update, in.Settings)
		if err != nil {
			return out, err
		}
		out.Settings = patch.Set(raw)
	}
	if v, ok := in.CredentialID.ValueOK(); ok {
		if v == nil {
			out.CredentialID = patch.Null[entity.CredentialID]()
		} else {
			out.CredentialID = patch.Set(entity.NewID[entity.CredentialKind](*v))
		}
	}
	return out, nil
}

func artifactStorageOrders(keys []*gen.ArtifactStorageOrderBy) []query.Order[artifactstorage.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[artifactstorage.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field artifactstorage.OrderField
			dir   *gen.OrderDirection
		}{
			{artifactstorage.OrderCreatedAt, k.CreatedAt}, {artifactstorage.OrderUpdatedAt, k.UpdatedAt},
			{artifactstorage.OrderName, k.Name}, {artifactstorage.OrderType, k.Type},
		} {
			if e.dir != nil {
				out = append(out, query.Order[artifactstorage.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func artifactStorageNamespaceRelation(f *gen.StorageNamespaceRelationFilter) *artifactstorage.NamespaceRelationFilter {
	if f == nil {
		return nil
	}
	out := &artifactstorage.NamespaceRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **artifactstorage.NamespaceFilter
		src *gen.StorageNamespaceFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c := artifactstorage.NamespaceFilter{
			EntityID: uuidFilter(m.src.EntityID), ArtifactStorageID: uuidFilter(m.src.ArtifactStorageID), Namespace: stringFilter(m.src.Namespace),
			CreatedAt: timeFilter(m.src.CreatedAt), UpdatedAt: timeFilter(m.src.UpdatedAt),
		}
		*m.dst = &c
	}
	return out
}

func adminArtifactStorageFilter(f gen.AdminArtifactStorageFilter) (artifactstorage.Filter, error) {
	out := artifactstorage.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Type: stringFilter(f.Type),
		StorageProxyName: stringFilter(f.StorageProxyName), CredentialID: uuidFilter(f.CredentialID),
		IsDefault: f.IsDefault, CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		Namespaces: artifactStorageNamespaceRelation(f.Namespaces), Labels: entityLabelRelationFilter(f.Labels),
	}
	if f.Settings != nil {
		raw, err := artifactStorageJSON(errcode.Search, f.Settings)
		if err != nil {
			return out, err
		}
		conds, err := artifactstorageapi.SettingsConds(raw)
		if err != nil {
			return out, err
		}
		out.Settings = conds
	}
	for _, m := range []struct {
		dst *[]artifactstorage.Filter
		src []*gen.AdminArtifactStorageFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]artifactstorage.Filter, len(m.src))
		for i, n := range m.src {
			c, err := adminArtifactStorageFilter(*n)
			if err != nil {
				return out, err
			}
			list[i] = c
		}
		*m.dst = list
	}
	return out, nil
}

// artifactStorageSearchInput converts the arguments of the search.
func artifactStorageSearchInput(ctx context.Context, filter *gen.AdminArtifactStorageFilter, orderBy []*gen.ArtifactStorageOrderBy, limit, offset *int) (artifactstorage.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return artifactstorage.SearchInput{}, err
	}
	in := artifactstorage.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		if in.Filter, err = adminArtifactStorageFilter(*filter); err != nil {
			return in, err
		}
	}
	if orderBy != nil {
		in.Order = artifactStorageOrders(orderBy)
	}
	return in, nil
}

func artifactStorageGroups(g *gen.ArtifactStorageGroupBy) []query.Group[artifactstorage.GroupField] {
	if g == nil {
		return nil
	}
	var out []query.Group[artifactstorage.GroupField]
	if g.Type != nil {
		out = append(out, query.Group[artifactstorage.GroupField]{Field: artifactstorage.GroupType})
	}
	for _, e := range []struct {
		field artifactstorage.GroupField
		group *gen.DateTimeGroup
	}{{artifactstorage.GroupCreatedAt, g.CreatedAt}, {artifactstorage.GroupUpdatedAt, g.UpdatedAt}} {
		if e.group == nil {
			continue
		}
		interval, tz := aggregateInterval(e.group.Interval), e.group.Timezone
		out = append(out, query.Group[artifactstorage.GroupField]{Field: e.field, Interval: &interval, Timezone: &tz})
	}
	return out
}

func artifactStorageAggregateOrders(keys []*gen.ArtifactStorageAggregateOrderBy) []query.Order[artifactstorage.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[artifactstorage.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part artifactstorage.AggregatePart
			dir  *gen.OrderDirection
		}{
			{artifactstorage.PartType, k.Type}, {artifactstorage.PartCreatedAt, k.CreatedAt},
			{artifactstorage.PartUpdatedAt, k.UpdatedAt}, {artifactstorage.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[artifactstorage.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func artifactStorageAggregate(groups []query.Group[artifactstorage.GroupField], res query.AggregateResult) *gen.ArtifactStorageAggregate {
	out := &gen.ArtifactStorageAggregate{
		Total:  &gen.ArtifactStorageAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ArtifactStorageAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, &gen.ArtifactStorageAggregateGroup{Key: artifactStorageGroupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// artifactStorageGroupKey puts the keys of a group on the fields of the request; a field not
// in the request is null.
func artifactStorageGroupKey(groups []query.Group[artifactstorage.GroupField], keys []query.GroupKey) *gen.ArtifactStorageGroupKey {
	out := &gen.ArtifactStorageGroupKey{}
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case artifactstorage.GroupType:
			out.Type = k.Text
		case artifactstorage.GroupCreatedAt:
			out.CreatedAt = k.Time
		case artifactstorage.GroupUpdatedAt:
			out.UpdatedAt = k.Time
		}
	}
	return out
}

func artifactStorageTypeNodes(list []artifactstorage.TypeInfo) []*gen.ArtifactStorageType {
	out := make([]*gen.ArtifactStorageType, len(list))
	for i, t := range list {
		keys := make([]string, len(t.QueryKeys))
		for j, k := range t.QueryKeys {
			keys[j] = k.Name
		}
		out[i] = &gen.ArtifactStorageType{
			Name:            string(t.Name),
			Enabled:         t.Enabled,
			SettingsSchema:  t.SettingsSchema,
			CredentialTypes: t.CredentialTypes,
			QueryKeys:       keys,
		}
	}
	return out
}

// artifactStorageNodes is the batch function of the ArtifactStorage loader: it reads the
// storages of keys in one bulk get and answers one node per key, in the order of keys. A
// storage that is missing or unreadable is a nil node and no error.
func (r *Resolver) artifactStorageNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ArtifactStorageID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, artifactStorageID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ArtifactStorages.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ArtifactStorage, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = artifactStorageNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
