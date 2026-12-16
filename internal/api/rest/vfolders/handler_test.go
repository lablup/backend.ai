package vfoldersrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/vfolders/gen"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func TestResponseUsesTheNamesOfTheEnums(t *testing.T) {
	got := response(vfolder.VFolder{
		State: lifecycle.StateReady, UsageMode: vfolder.UsageModel,
		DefaultMountPermission: vfolder.MountReadOnly, MountPermission: vfolder.MountReadWrite,
		Permissions: rbac.PermissionRead | rbac.PermissionUpdate,
	})
	if got.State != gen.VFolderStateReady || got.UsageMode != gen.Model || got.DefaultMountPermission != gen.VFolderMountPermission("read_only") ||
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
