package artifactrevision_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// After a scan a revision that cannot take an import is kept, and only a soft deleted artifact
// is an error.
func TestCheckImportAfterScan(t *testing.T) {
	for _, c := range []struct {
		name    string
		cur     artifactrevision.Revision
		ready   bool
		want    artifactrevision.ImportDecision
		wantErr bool
	}{
		{"scanned", artifactrevision.Revision{State: artifactrevision.StateScanned}, true, artifactrevision.ImportWrite, false},
		{"failed", artifactrevision.Revision{State: artifactrevision.StateFailed}, true, artifactrevision.ImportWrite, false},
		{"available", artifactrevision.Revision{State: artifactrevision.StateAvailable}, true, artifactrevision.ImportKeep, false},
		{"pulling", artifactrevision.Revision{State: artifactrevision.StatePulling}, true, artifactrevision.ImportKeep, false},
		{"verifying", artifactrevision.Revision{State: artifactrevision.StateVerifying}, true, artifactrevision.ImportKeep, false},
		{"cleaning", artifactrevision.Revision{State: artifactrevision.StateCleaning}, true, artifactrevision.ImportKeep, false},
		{"has a request", artifactrevision.Revision{State: artifactrevision.StateScanned, DesiredState: artifactrevision.DesiredAvailable}, true, artifactrevision.ImportKeep, false},
		{"needs approval", artifactrevision.Revision{State: artifactrevision.StateNeedsApproval}, true, artifactrevision.ImportKeep, false},
		{"soft deleted artifact", artifactrevision.Revision{State: artifactrevision.StateScanned}, false, artifactrevision.ImportWrite, true},
	} {
		got, err := artifactrevision.CheckImportAfterScan(c.cur, c.ready)
		if (err != nil) != c.wantErr || (err == nil && got != c.want) {
			t.Errorf("%s: CheckImportAfterScan() = %v, %v, want %v, error %v", c.name, got, err, c.want, c.wantErr)
		}
	}
}

func TestPlaceImport(t *testing.T) {
	folder := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	ns := entity.NewID[entity.StorageNamespaceKind](uuid.Must(uuid.NewV7()))
	if p, err := artifactrevision.PlaceImport(true, &folder, &ns); err != nil || p.VFolderID == nil || p.StorageNamespaceID != nil {
		t.Errorf("a vfolder = %+v, %v, want the vfolder only", p, err)
	}
	if p, err := artifactrevision.PlaceImport(false, nil, &ns); err != nil || p.VFolderID != nil || p.StorageNamespaceID == nil {
		t.Errorf("the default = %+v, %v, want the namespace only", p, err)
	}
	if _, err := artifactrevision.PlaceImport(true, nil, &ns); err == nil {
		t.Error("a vfolder that is gone is a conflict, not the default storage")
	} else if k, _ := errcode.KindOf(err); k != errcode.Conflict {
		t.Errorf("kind = %v, want Conflict", k)
	}
	if _, err := artifactrevision.PlaceImport(false, nil, nil); err == nil {
		t.Error("no vfolder and no default storage is invalid input")
	}
}
