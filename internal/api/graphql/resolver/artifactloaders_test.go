package resolver

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type recordingRevisions struct {
	artifactapi.RevisionOps
	asked [][]entity.ArtifactRevisionID
}

func (r *recordingRevisions) BulkGet(_ context.Context, ids []entity.ArtifactRevisionID) (query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision], error) {
	r.asked = append(r.asked, ids)
	return query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]{}, nil
}

type recordingRegistries struct {
	artifactapi.RegistryOps
	asked [][]entity.ArtifactRegistryScanID
}

func (r *recordingRegistries) BulkGetScans(_ context.Context, ids []entity.ArtifactRegistryScanID) (query.Partial[entity.ArtifactRegistryScanID, artifactregistry.Scan], error) {
	r.asked = append(r.asked, ids)
	return query.Partial[entity.ArtifactRegistryScanID, artifactregistry.Scan]{}, nil
}

// Two pair keys that share the revision are one id in the bulk read.
func TestRevisionNodesAskForASharedRevisionOnce(t *testing.T) {
	ops := &recordingRevisions{}
	r := &Resolver{ArtifactRevisions: ops}
	shared := uuid.Must(uuid.NewV7())
	keys := []nodeKey{{First: uuid.Must(uuid.NewV7()), Second: shared}, {First: uuid.Must(uuid.NewV7()), Second: shared}}
	out, errs := r.artifactRevisionNodes(t.Context(), keys)
	if errs != nil || len(out) != 2 {
		t.Fatalf("nodes = %v, errors = %v", out, errs)
	}
	if len(ops.asked) != 1 || len(ops.asked[0]) != 1 {
		t.Fatalf("asked = %v, want one read of one id", ops.asked)
	}
}

func TestScanNodesAskForASharedScanOnce(t *testing.T) {
	ops := &recordingRegistries{}
	r := &Resolver{ArtifactRegistries: ops}
	shared := uuid.Must(uuid.NewV7())
	keys := []nodeKey{{First: uuid.Must(uuid.NewV7()), Second: shared}, {First: uuid.Must(uuid.NewV7()), Second: shared}}
	out, errs := r.artifactRegistryScanNodes(t.Context(), keys)
	if errs != nil || len(out) != 2 {
		t.Fatalf("nodes = %v, errors = %v", out, errs)
	}
	if len(ops.asked) != 1 || len(ops.asked[0]) != 1 {
		t.Fatalf("asked = %v, want one read of one id", ops.asked)
	}
}
