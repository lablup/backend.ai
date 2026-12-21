package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func TestVFolderNodeCarriesTheOwnerEmailAndTheOwnerProjectName(t *testing.T) {
	email, project := "owner@example.com", "team"
	got := vfolderNode(vfolder.VFolder{OwnerUserEmail: &email, OwnerProjectName: &project})
	if got.OwnerUserEmail == nil || *got.OwnerUserEmail != email || got.OwnerProjectName == nil || *got.OwnerProjectName != project {
		t.Errorf("node = %+v, %+v", got.OwnerUserEmail, got.OwnerProjectName)
	}
	if none := vfolderNode(vfolder.VFolder{}); none.OwnerUserEmail != nil || none.OwnerProjectName != nil {
		t.Errorf("an unfilled vfolder = %+v, %+v, want null", none.OwnerUserEmail, none.OwnerProjectName)
	}
}
