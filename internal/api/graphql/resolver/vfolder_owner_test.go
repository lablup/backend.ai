package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func TestVFolderNodeCarriesTheOwnerFields(t *testing.T) {
	email, name, kind := "owner@example.com", "team", string(project.KindModelStore)
	got := vfolderNode(vfolder.VFolder{OwnerUserEmail: &email, OwnerProjectName: &name, OwnerProjectType: &kind})
	if got.OwnerUserEmail == nil || *got.OwnerUserEmail != email || got.OwnerProjectName == nil || *got.OwnerProjectName != name ||
		got.OwnerProjectType == nil || *got.OwnerProjectType != gen.ProjectTypeModelStore {
		t.Errorf("node = %+v, %+v, %+v", got.OwnerUserEmail, got.OwnerProjectName, got.OwnerProjectType)
	}
	if none := vfolderNode(vfolder.VFolder{}); none.OwnerUserEmail != nil || none.OwnerProjectName != nil || none.OwnerProjectType != nil {
		t.Errorf("an unfilled vfolder = %+v, %+v, %+v, want null", none.OwnerUserEmail, none.OwnerProjectName, none.OwnerProjectType)
	}
}
