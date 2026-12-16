package vfolderautomountsrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/vfolderautomounts/gen"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
)

func TestResponseUsesTheNamesOfTheEnums(t *testing.T) {
	for p, want := range map[vfolderautomount.MountPermission]gen.VFolderMountPermission{
		vfolderautomount.MountReadOnly: gen.ReadOnly, vfolderautomount.MountReadWrite: gen.ReadWrite,
	} {
		got := response(vfolderautomount.AutoMount{MountPermission: p, State: lifecycle.StateReady})
		if got.MountPermission != want || got.State != gen.Ready {
			t.Errorf("%q: permission = %q, state = %q", p, got.MountPermission, got.State)
		}
	}
}

func TestPermissionFilterNamesThePermissionOfTheDomain(t *testing.T) {
	rw, none := gen.ReadWrite, gen.None
	f, err := baseFilter(gen.VFolderAutoMountFilter{MountPermission: &gen.VFolderMountPermissionEnumFilter{Equals: &rw}})
	if err != nil {
		t.Fatal(err)
	}
	if f.MountPermission == nil || f.MountPermission.Equals == nil || *f.MountPermission.Equals != vfolderautomount.MountReadWrite {
		t.Fatalf("filter = %+v, want rw", f.MountPermission)
	}
	if _, err := baseFilter(gen.VFolderAutoMountFilter{MountPermission: &gen.VFolderMountPermissionEnumFilter{Equals: &none}}); err == nil {
		t.Error("none is not a permission of an auto mount: want an error")
	}
}
