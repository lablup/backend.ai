package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// artifactResolvers is the part of the Resolver the Artifact resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type artifactResolvers struct {
	// ArtifactOps runs the operations of the artifact.
	ArtifactOps artifactapi.ArtifactOps
}

// UseArtifacts sets the operations of the artifact.
func (r *Resolver) UseArtifacts(ops artifactapi.ArtifactOps) { r.ArtifactOps = ops }

func (*artifactResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[artifactTypeName] = dataloadgen.NewLoader(r.artifactNodes, opts...)
}

// artifactTypeName is the GraphQL type name of an artifact, the type name of its Relay id.
const artifactTypeName = "Artifact"

func artifactID(id uuid.UUID) entity.ArtifactID { return entity.NewID[entity.ArtifactKind](id) }

func artifactNode(v artifact.Artifact) *gen.Artifact {
	out := &gen.Artifact{
		ID: compat.EncodeID(artifactTypeName, v.ID), EntityID: v.ID.UUID(), Type: gen.ArtifactType(strings.ToUpper(v.Type)),
		Name: v.Name, Description: v.Description, Readonly: v.Readonly, RegistryID: v.RegistryID.UUID(),
		SourceRegistryType: v.SourceRegistryType, SourceRegistryID: v.SourceRegistryID,
		State:     gen.ArtifactState(strings.ToUpper(string(v.State))),
		ScannedAt: v.ScannedAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if len(v.Extra) > 0 {
		var extra any
		if err := json.Unmarshal(v.Extra, &extra); err == nil {
			out.Extra = extra
		}
	}
	return out
}

// artifactUpdateInput converts an update input: a field left out is omitted, and a null
// description clears it.
func artifactUpdateInput(in gen.UpdateArtifactInput) artifact.UpdateInput {
	var out artifact.UpdateInput
	if d, set := in.Description.ValueOK(); set {
		if d == nil {
			out.Description = patch.Null[string]()
		} else {
			out.Description = patch.Set(*d)
		}
	}
	if in.Readonly != nil {
		out.Readonly = patch.Set(*in.Readonly)
	}
	return out
}

func artifactOrders(keys []*gen.ArtifactOrderBy) []query.Order[artifact.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[artifact.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field artifact.OrderField
			dir   *gen.OrderDirection
		}{
			{artifact.OrderCreatedAt, k.CreatedAt}, {artifact.OrderUpdatedAt, k.UpdatedAt}, {artifact.OrderName, k.Name},
			{artifact.OrderType, k.Type}, {artifact.OrderScannedAt, k.ScannedAt},
		} {
			if e.dir != nil {
				out = append(out, query.Order[artifact.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// artifactFields are the fields the nested and the admin artifact filters share.
type artifactFields struct {
	EntityID           *gen.UUIDFilter
	Type               *gen.ArtifactTypeEnumFilter
	Name               *gen.StringFilter
	RegistryID         *gen.UUIDFilter
	SourceRegistryType *gen.StringFilter
	Readonly           *bool
	State              *gen.ArtifactStateEnumFilter
	ScannedAt          *gen.DateTimeFilter
	CreatedAt          *gen.DateTimeFilter
	UpdatedAt          *gen.DateTimeFilter
}

func artifactFilterOf(f artifactFields) artifact.Filter {
	out := artifact.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), RegistryID: uuidFilter(f.RegistryID),
		SourceRegistryType: stringFilter(f.SourceRegistryType), Readonly: f.Readonly,
		ScannedAt: timeFilter(f.ScannedAt), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if t := f.Type; t != nil {
		out.Type = enumFilter[gen.ArtifactType, string](t.Equals, t.NotEquals, t.In, t.NotIn)
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.ArtifactState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

// nestedArtifactFilter converts the filter of the artifacts under a registry.
func nestedArtifactFilter(f gen.ArtifactFilter) artifact.Filter {
	return artifactFilterOf(artifactFields{
		f.EntityID, f.Type, f.Name, f.RegistryID, f.SourceRegistryType, f.Readonly, f.State, f.ScannedAt, f.CreatedAt, f.UpdatedAt,
	})
}

// adminArtifactFilter converts the filter of the search.
func adminArtifactFilter(f gen.AdminArtifactFilter) (artifact.Filter, error) {
	out := artifactFilterOf(artifactFields{
		f.EntityID, f.Type, f.Name, f.RegistryID, f.SourceRegistryType, f.Readonly, f.State, f.ScannedAt, f.CreatedAt, f.UpdatedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	var err error
	if r := f.Registry; r != nil {
		if out.Registry, err = deploymentRelation(r.Some, r.Every, r.None, r.Exists, artifactRegistryRelationFilter); err != nil {
			return artifact.Filter{}, err
		}
	}
	if r := f.Revisions; r != nil {
		out.Revisions, _ = deploymentRelation(r.Some, r.Every, r.None, r.Exists, func(v gen.ArtifactRevisionFilter) (artifact.RevisionFilter, error) {
			return artifactRevisionRelationFilter(nestedArtifactRevisionFilter(v)), nil
		})
	}
	for _, n := range []struct {
		dst  *[]artifact.Filter
		list []*gen.AdminArtifactFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if *n.dst, err = nestedAdminArtifactFilters(n.list); err != nil {
			return out, err
		}
	}
	return out, nil
}

func nestedAdminArtifactFilters(list []*gen.AdminArtifactFilter) ([]artifact.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]artifact.Filter, len(list))
	for i, f := range list {
		c, err := adminArtifactFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// artifactGroups returns the group fields a request sets, in the fixed order type, state,
// registryId.
func artifactGroups(g *gen.ArtifactGroupBy) ([]query.Group[artifact.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[artifact.GroupField]
	for _, e := range []struct {
		set          bool
		includeEmpty *bool
		field        artifact.GroupField
	}{
		{g.Type != nil, enumGroupEmpty(g.Type), artifact.GroupType},
		{g.State != nil, enumGroupEmpty(g.State), artifact.GroupState},
		{g.RegistryID != nil, nil, artifact.GroupRegistryID},
	} {
		if !e.set {
			continue
		}
		if e.includeEmpty != nil && *e.includeEmpty {
			return nil, artifactapi.ArtifactInvalidFilter(artifactapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[artifact.GroupField]{Field: e.field})
	}
	return out, nil
}

func enumGroupEmpty(g *gen.EnumGroup) *bool {
	if g == nil {
		return nil
	}
	return g.IncludeEmpty
}

func artifactAggregateOrders(keys []*gen.ArtifactAggregateOrderBy) []query.Order[artifact.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[artifact.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part artifact.AggregatePart
			dir  *gen.OrderDirection
		}{
			{artifact.PartType, k.Type}, {artifact.PartState, k.State}, {artifact.PartRegistryID, k.RegistryID}, {artifact.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[artifact.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func artifactAggregate(groups []query.Group[artifact.GroupField], res query.AggregateResult) *gen.ArtifactAggregate {
	out := &gen.ArtifactAggregate{
		Total:  &gen.ArtifactAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ArtifactAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := &gen.ArtifactGroupKey{}
		for i, f := range groups {
			k := g.Keys[i]
			switch f.Field {
			case artifact.GroupType:
				if k.Text != nil {
					t := gen.ArtifactType(strings.ToUpper(*k.Text))
					key.Type = &t
				}
			case artifact.GroupState:
				if k.Text != nil {
					s := gen.ArtifactState(strings.ToUpper(*k.Text))
					key.State = &s
				}
			case artifact.GroupRegistryID:
				key.RegistryID = k.UUID
			}
		}
		out.Groups = append(out.Groups, &gen.ArtifactAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func artifactPayload(res query.Partial[entity.ArtifactID, artifact.Artifact]) *gen.PartialBulkArtifactPayload {
	out := &gen.PartialBulkArtifactPayload{
		Successes: make([]*gen.Artifact, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, artifactNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: artifactapi.FailureMessage(f.Err)})
	}
	return out
}

func artifactIDs(ids []uuid.UUID) []entity.ArtifactID {
	out := make([]entity.ArtifactID, len(ids))
	for i, id := range ids {
		out[i] = artifactID(id)
	}
	return out
}

// artifactNodes is the batch function of the Artifact loader: one bulk get, one node per
// key. An artifact that is missing or unreadable is a nil node and no error.
func (r *Resolver) artifactNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ArtifactID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, artifactID(k.First))
		}
	}
	if len(want) == 0 || r.ArtifactOps == nil {
		return out, nil
	}
	res, err := r.ArtifactOps.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Artifact, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = artifactNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// artifactRegistryRelationFilter converts the filter on the registry of an artifact.
func artifactRegistryRelationFilter(f gen.ArtifactRegistryFilter) (artifact.RegistryFilter, error) {
	out := artifact.RegistryFilter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Type: stringFilter(f.Type), URL: stringFilter(f.URL),
		CredentialID: uuidFilter(f.CredentialID), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	var err error
	if out.Settings, err = artifactRegistrySettingsConds(f.Settings, artifactapi.ArtifactInvalidFilter); err != nil {
		return artifact.RegistryFilter{}, err
	}
	return out, nil
}

// artifactRegistrySettingsConds converts the `settings` condition of a registry filter, nil
// for none.
func artifactRegistrySettingsConds(v any, invalid func(string) error) ([]entityext.KeyValue, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, invalid("settings is not valid JSON")
	}
	return artifactapi.SettingsConds(raw, invalid)
}

// artifactRevisionRelationFilter converts the filter on a revision of an artifact.
func artifactRevisionRelationFilter(f artifactrevision.Filter) artifact.RevisionFilter {
	return artifact.RevisionFilter{
		FieldID: f.FieldID, ArtifactID: f.ArtifactID, Version: f.Version, SizeBytes: f.SizeBytes,
		DesiredState: stringEnum(f.DesiredState), State: stringEnum(f.State), RemoteState: stringEnum(f.RemoteState),
		StorageNamespaceID: f.StorageNamespaceID, TargetVFolderID: f.TargetVFolderID,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, SourceUpdatedAt: f.SourceUpdatedAt,
	}
}

// stringEnum turns the enum filter of a revision into one of plain strings.
func stringEnum[T ~string](f *query.EnumFilter[T]) *query.EnumFilter[string] {
	if f == nil {
		return nil
	}
	out := &query.EnumFilter[string]{}
	if f.Equals != nil {
		out.Equals = new(string(*f.Equals))
	}
	if f.NotEquals != nil {
		out.NotEquals = new(string(*f.NotEquals))
	}
	for _, v := range f.In {
		out.In = append(out.In, string(v))
	}
	for _, v := range f.NotIn {
		out.NotIn = append(out.NotIn, string(v))
	}
	return out
}
