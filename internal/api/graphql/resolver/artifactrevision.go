package resolver

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// artifactRevisionResolvers is the part of the Resolver the ArtifactRevision resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type artifactRevisionResolvers struct {
	// ArtifactRevisions runs the operations of the artifact revision.
	ArtifactRevisions artifactapi.RevisionOps
}

// UseArtifactRevisions sets the operations of the artifact revision.
func (r *Resolver) UseArtifactRevisions(ops artifactapi.RevisionOps) { r.ArtifactRevisions = ops }

func (*artifactRevisionResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[artifactRevisionTypeName] = dataloadgen.NewLoader(r.artifactRevisionNodes, opts...)
}

// artifactRevisionTypeName is the GraphQL type name of an artifact revision. Its Relay id is the
// pair of the artifact and the revision.
const artifactRevisionTypeName = "ArtifactRevision"

func artifactRevisionID(id uuid.UUID) entity.ArtifactRevisionID {
	return entity.NewFieldID[entity.ArtifactRevisionKind](id)
}

func artifactRevisionNode(v artifactrevision.Revision) *gen.ArtifactRevision {
	out := &gen.ArtifactRevision{
		ID: compat.EncodePairID(artifactRevisionTypeName, v.ArtifactID.UUID(), v.ID.UUID()), FieldID: v.ID.UUID(), ArtifactID: v.ArtifactID.UUID(),
		Version: v.Version, Readme: v.Readme, SizeBytes: v.SizeBytes, Digest: v.Digest, StoragePrefix: v.StoragePrefix,
		State:           gen.ArtifactRevisionState(strings.ToUpper(string(v.State))),
		SourceCreatedAt: v.SourceCreatedAt, SourceUpdatedAt: v.SourceUpdatedAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.DesiredState != artifactrevision.NoRequest {
		d := gen.ArtifactRevisionDesiredState(strings.ToUpper(string(v.DesiredState)))
		out.DesiredState = &d
	}
	if v.RemoteState != nil {
		s := gen.ArtifactRemoteState(strings.ToUpper(string(*v.RemoteState)))
		out.RemoteState = &s
	}
	if v.TargetVFolderID != nil {
		id := v.TargetVFolderID.UUID()
		out.TargetVfolderID = &id
	}
	if v.StorageNamespaceID != nil {
		id := v.StorageNamespaceID.UUID()
		out.StorageNamespaceID = &id
	}
	results := v.VerifierResults()
	out.VerificationResults = make([]*gen.ArtifactVerificationResult, len(results))
	for i, r := range results {
		md := make([]*gen.ArtifactVerifierMetadata, len(r.Metadata))
		for j, kv := range r.Metadata {
			md[j] = &gen.ArtifactVerifierMetadata{Key: kv.Key, Value: kv.Value}
		}
		out.VerificationResults[i] = &gen.ArtifactVerificationResult{
			Verifier: r.Verifier, Success: r.Success, InfectedCount: r.InfectedCount, ScannedCount: r.ScannedCount,
			ScannedAt: r.ScannedAt, ScanTimeSeconds: r.ScanTimeSeconds, Metadata: md, Error: r.Error,
		}
	}
	return out
}

func artifactRevisionImportInput(in gen.ImportArtifactRevisionInput) artifactrevision.ImportInput {
	out := artifactrevision.ImportInput{StoragePrefix: in.StoragePrefix, Force: in.Force != nil && *in.Force}
	if in.TargetVfolderID != nil {
		id := entity.NewID[entity.VFolderKind](*in.TargetVfolderID)
		out.TargetVFolderID = &id
	}
	if in.CredentialID != nil {
		id := entity.NewID[entity.CredentialKind](*in.CredentialID)
		out.CredentialID = &id
	}
	return out
}

func artifactRevisionOrders(keys []*gen.ArtifactRevisionOrderBy) []query.Order[artifactrevision.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[artifactrevision.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field artifactrevision.OrderField
			dir   *gen.OrderDirection
		}{
			{artifactrevision.OrderCreatedAt, k.CreatedAt}, {artifactrevision.OrderUpdatedAt, k.UpdatedAt},
			{artifactrevision.OrderVersion, k.Version}, {artifactrevision.OrderSizeBytes, k.SizeBytes},
			{artifactrevision.OrderState, k.State},
		} {
			if e.dir != nil {
				out = append(out, query.Order[artifactrevision.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// artifactRevisionFields are the fields the nested and the admin revision filters share.
type artifactRevisionFields struct {
	FieldID, ArtifactID, StorageNamespaceID, TargetVfolderID *gen.UUIDFilter
	Version                                                  *gen.StringFilter
	SizeBytes                                                *gen.BigIntFilter
	DesiredState                                             *gen.ArtifactRevisionDesiredStateEnumFilter
	State                                                    *gen.ArtifactRevisionStateEnumFilter
	RemoteState                                              *gen.ArtifactRemoteStateEnumFilter
	CreatedAt, UpdatedAt, SourceUpdatedAt                    *gen.DateTimeFilter
}

func artifactRevisionFilterOf(f artifactRevisionFields) artifactrevision.Filter {
	out := artifactrevision.Filter{
		FieldID: uuidFilter(f.FieldID), ArtifactID: uuidFilter(f.ArtifactID), Version: stringFilter(f.Version),
		SizeBytes: bigIntFilter(f.SizeBytes), StorageNamespaceID: uuidFilter(f.StorageNamespaceID),
		TargetVFolderID: uuidFilter(f.TargetVfolderID),
		CreatedAt:       timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt), SourceUpdatedAt: timeFilter(f.SourceUpdatedAt),
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.ArtifactRevisionDesiredState, artifactrevision.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.ArtifactRevisionState, artifactrevision.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.RemoteState; s != nil {
		out.RemoteState = enumFilter[gen.ArtifactRemoteState, artifactrevision.RemoteState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

// nestedArtifactRevisionFilter converts the filter of the revisions under an artifact.
func nestedArtifactRevisionFilter(f gen.ArtifactRevisionFilter) artifactrevision.Filter {
	return artifactRevisionFilterOf(artifactRevisionFields{
		f.FieldID, f.ArtifactID, f.StorageNamespaceID, f.TargetVfolderID, f.Version, f.SizeBytes, f.DesiredState, f.State,
		f.RemoteState, f.CreatedAt, f.UpdatedAt, f.SourceUpdatedAt,
	})
}

func adminArtifactRevisionFilter(f gen.AdminArtifactRevisionFilter) artifactrevision.Filter {
	out := artifactRevisionFilterOf(artifactRevisionFields{
		f.FieldID, f.ArtifactID, f.StorageNamespaceID, f.TargetVfolderID, f.Version, f.SizeBytes, f.DesiredState, f.State,
		f.RemoteState, f.CreatedAt, f.UpdatedAt, f.SourceUpdatedAt,
	})
	for _, n := range []struct {
		dst  *[]artifactrevision.Filter
		list []*gen.AdminArtifactRevisionFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if n.list == nil {
			continue
		}
		*n.dst = make([]artifactrevision.Filter, len(n.list))
		for i, c := range n.list {
			(*n.dst)[i] = adminArtifactRevisionFilter(*c)
		}
	}
	return out
}

func artifactRevisionPayload(res query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]) *gen.PartialBulkArtifactRevisionPayload {
	out := &gen.PartialBulkArtifactRevisionPayload{
		Successes: make([]*gen.ArtifactRevision, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, artifactRevisionNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: artifactapi.FailureMessage(f.Err)})
	}
	return out
}

// artifactRevisionNodes is the batch function of the ArtifactRevision loader: one bulk get of
// the revisions of the pairs of keys, one node per key. A revision that is missing, unreadable
// or under another artifact than the pair names, and a key that is not of a pair, is a nil node
// and no error.
func (r *Resolver) artifactRevisionNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ArtifactRevisionID
	for _, k := range keys {
		if !k.isRow() && !slices.Contains(want, artifactRevisionID(k.Second)) {
			want = append(want, artifactRevisionID(k.Second))
		}
	}
	if len(want) == 0 || r.ArtifactRevisions == nil {
		return out, nil
	}
	res, err := r.ArtifactRevisions.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]artifactrevision.Revision, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = v
	}
	for i, k := range keys {
		if v, ok := found[k.Second]; ok && !k.isRow() && v.ArtifactID.UUID() == k.First {
			out[i] = artifactRevisionNode(v)
		}
	}
	return out, nil
}
