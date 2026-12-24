package vfoldersrest

import (
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/vfolders/gen"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func TestResponseUsesTheNamesOfTheEnums(t *testing.T) {
	got := response(vfolder.VFolder{
		State: lifecycle.StateReady, UsageMode: vfolder.UsageModel,
		DefaultMountPermission: vfolder.MountReadOnly, MountPermission: vfolder.MountReadWrite,
		Permissions: rbac.PermissionRead | rbac.PermissionUpdate,
	})
	if got.State != gen.VFolderStateReady || got.UsageMode != gen.VFolderUsageModeModel || got.DefaultMountPermission != gen.VFolderMountPermission("read_only") ||
		got.MountPermission != gen.VFolderMountPermission("read_write") {
		t.Errorf("response = %+v", got)
	}
	if len(got.Permissions) != 2 || got.Permissions[0] != gen.Read || got.Permissions[1] != gen.Update {
		t.Errorf("permissions = %v, want read and update", got.Permissions)
	}
	if got.DesiredState != nil {
		t.Errorf("desired state = %v, want null", *got.DesiredState)
	}
}

func TestAutoMountFilterNamesThePermissionOfTheDomain(t *testing.T) {
	rw, none := gen.VFolderMountPermission("read_write"), gen.VFolderMountPermission("none")
	f, err := autoMountFilter(gen.VFolderAutoMountFilter{MountPermission: &gen.VFolderMountPermissionEnumFilter{Equals: &rw}})
	if err != nil {
		t.Fatal(err)
	}
	if f.MountPermission == nil || f.MountPermission.Equals == nil || *f.MountPermission.Equals != vfolder.MountReadWrite {
		t.Fatalf("filter = %+v, want rw", f.MountPermission)
	}
	if _, err := autoMountFilter(gen.VFolderAutoMountFilter{MountPermission: &gen.VFolderMountPermissionEnumFilter{Equals: &none}}); err != nil {
		t.Errorf("none is a name of the enum: %v", err)
	}
}

func TestPermissionOfRejectsAnotherName(t *testing.T) {
	if _, err := permissionOf(gen.VFolderMountPermission("rw"), "update"); err == nil {
		t.Error("rw is the stored value, not a name of the enum: want an error")
	}
}

func TestResponseCarriesTheOwnerEmailAndTheOwnerProjectName(t *testing.T) {
	email, name, kind := "owner@example.com", "team", string(project.KindModelStore)
	got := response(vfolder.VFolder{OwnerUserEmail: &email, OwnerProjectName: &name, OwnerProjectType: &kind})
	if got.OwnerUserEmail == nil || *got.OwnerUserEmail != email || got.OwnerProjectName == nil || *got.OwnerProjectName != name ||
		got.OwnerProjectType == nil || *got.OwnerProjectType != gen.ProjectTypeModelStore {
		t.Errorf("response = %+v, %+v, %+v", got.OwnerUserEmail, got.OwnerProjectName, got.OwnerProjectType)
	}
	none := response(vfolder.VFolder{})
	if none.OwnerUserEmail != nil || none.OwnerProjectName != nil || none.OwnerProjectType != nil {
		t.Errorf("an unfilled vfolder = %+v, %+v, %+v, want null", none.OwnerUserEmail, none.OwnerProjectName, none.OwnerProjectType)
	}
}

func TestResponseCarriesTheQuotaScopeUsage(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	got := response(vfolder.VFolder{QuotaScopeUsage: &vfolder.QuotaScopeUsage{UsedBytes: 0, ComputedAt: at}})
	if u := got.QuotaScopeUsage; u == nil || u.UsedBytes != 0 || !u.ComputedAt.Equal(at) {
		t.Errorf("usage = %+v, want 0 bytes computed at %s", u, at)
	}
	if none := response(vfolder.VFolder{}); none.QuotaScopeUsage != nil {
		t.Errorf("an unfilled vfolder = %+v, want null", none.QuotaScopeUsage)
	}
}
