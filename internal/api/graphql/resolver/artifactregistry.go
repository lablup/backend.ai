package resolver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// artifactRegistryResolvers is the part of the Resolver the ArtifactRegistry resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type artifactRegistryResolvers struct {
	// ArtifactRegistries runs the operations of the artifact registry.
	ArtifactRegistries artifactapi.RegistryOps
}

// UseArtifactRegistries sets the operations of the artifact registry.
func (r *Resolver) UseArtifactRegistries(ops artifactapi.RegistryOps) { r.ArtifactRegistries = ops }

func (*artifactRegistryResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[artifactRegistryTypeName] = dataloadgen.NewLoader(r.artifactRegistryNodes, opts...)
	nodes[artifactRegistryScanTypeName] = dataloadgen.NewLoader(r.artifactRegistryScanNodes, opts...)
}

// artifactRegistryTypeName is the GraphQL type name of an artifact registry, the type name of
// its Relay id.
const artifactRegistryTypeName = "ArtifactRegistry"

// artifactRegistryScanTypeName is the GraphQL type name of a scan of an artifact registry. Its
// Relay id is the pair of the registry and the scan.
const artifactRegistryScanTypeName = "ArtifactRegistryScan"

func artifactRegistryID(id uuid.UUID) entity.ArtifactRegistryID {
	return entity.NewID[entity.ArtifactRegistryKind](id)
}

func artifactRegistryScanID(id uuid.UUID) entity.ArtifactRegistryScanID {
	return entity.NewFieldID[entity.ArtifactRegistryScanKind](id)
}

func artifactRegistryNode(v artifactregistry.Registry) *gen.ArtifactRegistry {
	out := &gen.ArtifactRegistry{
		ID: compat.EncodeID(artifactRegistryTypeName, v.ID), EntityID: v.ID.UUID(), Name: v.Name, Type: v.Type, URL: v.URL,
		Settings: v.Settings.JSON(), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.CredentialID != nil {
		id := v.CredentialID.UUID()
		out.CredentialID = &id
	}
	return out
}

func artifactRegistryScanNode(v artifactregistry.Scan) *gen.ArtifactRegistryScan {
	out := &gen.ArtifactRegistryScan{
		ID:                 compat.EncodePairID(artifactRegistryScanTypeName, v.RegistryID.UUID(), v.ID.UUID()),
		FieldID:            v.ID.UUID(),
		ArtifactRegistryID: v.RegistryID.UUID(),
		Limit:              v.Options.Limit,
		Search:             v.Options.Search,
		Models:             make([]*gen.ArtifactScanModel, len(v.Options.Models)),
		State:              gen.ArtifactRegistryScanState(strings.ToUpper(string(v.State))),
		CreatedAt:          v.CreatedAt,
		UpdatedAt:          v.UpdatedAt,
	}
	if t := v.Options.ArtifactType; t != nil {
		a := gen.ArtifactType(strings.ToUpper(*t))
		out.ArtifactType = &a
	}
	if k := v.Options.SortKey; k != nil {
		s := gen.ArtifactScanSortKey(strings.ToUpper(*k))
		out.SortKey = &s
	}
	if v.DesiredState != artifactregistry.ScanNoRequest {
		d := gen.ArtifactRegistryScanDesiredState(strings.ToUpper(string(v.DesiredState)))
		out.DesiredState = &d
	}
	for i, m := range v.Options.Models {
		out.Models[i] = &gen.ArtifactScanModel{ModelID: m.ModelID, Revision: m.Revision}
	}
	if v.ArtifactRevisionID != nil {
		id := v.ArtifactRevisionID.UUID()
		out.ArtifactRevisionID = &id
	}
	return out
}

func artifactModelImportInput(id uuid.UUID, in gen.ImportArtifactModelInput) artifactregistry.ImportModelInput {
	out := artifactregistry.ImportModelInput{RegistryID: artifactRegistryID(id), ModelID: in.ModelID, Revision: in.Revision}
	if in.CredentialID != nil {
		c := entity.NewID[entity.CredentialKind](*in.CredentialID)
		out.CredentialID = &c
	}
	if in.TargetVfolderID != nil {
		v := entity.NewID[entity.VFolderKind](*in.TargetVfolderID)
		out.TargetVFolderID = &v
	}
	return out
}

func artifactRegistrySettings(op errcode.Operation, v any) (entityext.Settings, error) {
	if v == nil {
		return entityext.Settings{}, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return entityext.Settings{}, artifactapi.RegistryInvalidInput(op, "settings is not valid JSON")
	}
	s, err := entityext.NewSettings(raw)
	if err != nil {
		return entityext.Settings{}, errcode.NewEntity(artifactregistry.Type(), op, errcode.InvalidInput).WithMsg("settings is not a JSON object").Wrap(err)
	}
	return s, nil
}

// artifactRegistryUpdateInput converts an update input: a field left out is omitted, and a
// null credentialId removes the credential.
func artifactRegistryUpdateInput(in gen.UpdateArtifactRegistryInput) (artifactregistry.UpdateInput, error) {
	var out artifactregistry.UpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if in.URL != nil {
		out.URL = patch.Set(*in.URL)
	}
	if in.Settings != nil {
		s, err := artifactRegistrySettings(errcode.Update, in.Settings)
		if err != nil {
			return out, err
		}
		out.Settings = patch.Set(s)
	}
	if id, set := in.CredentialID.ValueOK(); set {
		if id == nil {
			out.CredentialID = patch.Null[entity.CredentialID]()
		} else {
			out.CredentialID = patch.Set(entity.NewID[entity.CredentialKind](*id))
		}
	}
	return out, nil
}

func artifactRegistryOrders(keys []*gen.ArtifactRegistryOrderBy) []query.Order[artifactregistry.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[artifactregistry.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field artifactregistry.OrderField
			dir   *gen.OrderDirection
		}{
			{artifactregistry.OrderCreatedAt, k.CreatedAt}, {artifactregistry.OrderUpdatedAt, k.UpdatedAt},
			{artifactregistry.OrderName, k.Name}, {artifactregistry.OrderType, k.Type},
		} {
			if e.dir != nil {
				out = append(out, query.Order[artifactregistry.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// adminArtifactRegistryFilter converts the filter of the search.
func adminArtifactRegistryFilter(f gen.AdminArtifactRegistryFilter) (artifactregistry.Filter, error) {
	var out artifactregistry.Filter
	var err error
	if out.Settings, err = artifactRegistrySettingsConds(f.Settings, artifactapi.RegistryInvalidFilter); err != nil {
		return out, err
	}
	if r := f.Artifacts; r != nil {
		out.Artifacts, _ = deploymentRelation(r.Some, r.Every, r.None, r.Exists, func(v gen.ArtifactFilter) (artifactregistry.ArtifactFilter, error) {
			return registryArtifactFilter(nestedArtifactFilter(v)), nil
		})
	}
	out.Name, out.URL, out.Type = stringFilter(f.Name), stringFilter(f.URL), stringFilter(f.Type)
	out.EntityID, out.CredentialID = uuidFilter(f.EntityID), uuidFilter(f.CredentialID)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	out.Labels = entityLabelRelationFilter(f.Labels)
	for _, n := range []struct {
		dst  *[]artifactregistry.Filter
		list []*gen.AdminArtifactRegistryFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if *n.dst, err = nestedArtifactRegistryFilters(n.list); err != nil {
			return out, err
		}
	}
	return out, nil
}

// readableArtifactRegistryFilter converts the filter of the search of the readable registries.
func readableArtifactRegistryFilter(f gen.ArtifactRegistryFilter) (artifactregistry.Filter, error) {
	var out artifactregistry.Filter
	var err error
	if out.Settings, err = artifactRegistrySettingsConds(f.Settings, artifactapi.RegistryInvalidFilter); err != nil {
		return out, err
	}
	out.Name, out.URL, out.Type = stringFilter(f.Name), stringFilter(f.URL), stringFilter(f.Type)
	out.EntityID, out.CredentialID = uuidFilter(f.EntityID), uuidFilter(f.CredentialID)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	return out, nil
}

func nestedArtifactRegistryFilters(list []*gen.AdminArtifactRegistryFilter) ([]artifactregistry.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]artifactregistry.Filter, len(list))
	for i, f := range list {
		c, err := adminArtifactRegistryFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func artifactRegistryAggregateOrders(keys []*gen.ArtifactRegistryAggregateOrderBy) []query.Order[artifactregistry.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[artifactregistry.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part artifactregistry.AggregatePart
			dir  *gen.OrderDirection
		}{{artifactregistry.PartType, k.Type}, {artifactregistry.PartCount, k.Count}} {
			if e.dir != nil {
				out = append(out, query.Order[artifactregistry.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func artifactRegistryAggregate(groups []query.Group[artifactregistry.GroupField], res query.AggregateResult) *gen.ArtifactRegistryAggregate {
	out := &gen.ArtifactRegistryAggregate{
		Total:  &gen.ArtifactRegistryAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ArtifactRegistryAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := &gen.ArtifactRegistryGroupKey{}
		for i, f := range groups {
			if f.Field == artifactregistry.GroupType {
				key.Type = g.Keys[i].Text
			}
		}
		out.Groups = append(out.Groups, &gen.ArtifactRegistryAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func artifactScanInput(in gen.ScanArtifactRegistryInput) artifactregistry.ScanOptions {
	o := artifactregistry.ScanOptions{Limit: in.Limit, Search: in.Search}
	if in.ArtifactType != nil {
		v := strings.ToLower(string(*in.ArtifactType))
		o.ArtifactType = &v
	}
	if in.SortKey != nil {
		v := strings.ToLower(string(*in.SortKey))
		o.SortKey = &v
	}
	if in.Models != nil {
		o.Models = make([]artifactregistry.ScanModel, len(in.Models))
		for i, m := range in.Models {
			o.Models[i] = artifactregistry.ScanModel{ModelID: m.ModelID, Revision: m.Revision}
		}
	}
	return o
}

func artifactRegistryPayload(res query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry]) *gen.PartialBulkArtifactRegistryPayload {
	out := &gen.PartialBulkArtifactRegistryPayload{
		Successes: make([]*gen.ArtifactRegistry, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, artifactRegistryNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: artifactapi.FailureMessage(f.Err)})
	}
	return out
}

func scanFilter(f *gen.ArtifactRegistryScanFilter) artifactregistry.ScanFilter {
	var out artifactregistry.ScanFilter
	if f == nil {
		return out
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.ArtifactRegistryScanState, artifactregistry.ScanState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.CreatedAt = timeFilter(f.CreatedAt)
	return out
}

// artifactRegistryNodes is the batch function of the ArtifactRegistry loader: one bulk get,
// one node per key. A registry that is missing or unreadable is a nil node and no error.
func (r *Resolver) artifactRegistryNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ArtifactRegistryID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, artifactRegistryID(k.First))
		}
	}
	if len(want) == 0 || r.ArtifactRegistries == nil {
		return out, nil
	}
	res, err := r.ArtifactRegistries.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ArtifactRegistry, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = artifactRegistryNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// artifactRegistryScanNodes is the batch function of the ArtifactRegistryScan loader: one bulk
// get of the scans of the pairs of keys. A scan that is missing, unreadable or under another
// registry than the pair names, and a key that is not of a pair, is a nil node and no error.
func (r *Resolver) artifactRegistryScanNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ArtifactRegistryScanID
	for _, k := range keys {
		if !k.isRow() && !slices.Contains(want, artifactRegistryScanID(k.Second)) {
			want = append(want, artifactRegistryScanID(k.Second))
		}
	}
	if len(want) == 0 || r.ArtifactRegistries == nil {
		return out, nil
	}
	res, err := r.ArtifactRegistries.BulkGetScans(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]artifactregistry.Scan, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = v
	}
	for i, k := range keys {
		if v, ok := found[k.Second]; ok && !k.isRow() && v.RegistryID.UUID() == k.First {
			out[i] = artifactRegistryScanNode(v)
		}
	}
	return out, nil
}

// registryArtifactFilter converts the filter on an artifact of a registry.
func registryArtifactFilter(f artifact.Filter) artifactregistry.ArtifactFilter {
	return artifactregistry.ArtifactFilter{
		EntityID: f.EntityID, Type: f.Type, Name: f.Name, RegistryID: f.RegistryID, SourceRegistryType: f.SourceRegistryType,
		Readonly: f.Readonly, State: f.State, ScannedAt: f.ScannedAt, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}
