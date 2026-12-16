package vfolderautomount_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
)

func TestCheckDestination(t *testing.T) {
	for _, tc := range []struct {
		dest string
		ok   bool
	}{
		{"data", true},
		{"a/b", true},
		{"/home/work/data", true},
		{"/mnt-data", true},
		{"/data", true},
		{".ssh", false},
		{".bashrc", false},
		{"sub/../.ssh", false},
		{"/home/work/.zsh_profile", false},
		{"/etc", false},
		{"/etc/foo", false},
		{"/", false},
		{"/home", false},
		{"/home/work", false},
		{"..", false},
		{"", false},
	} {
		err := vfolderautomount.CheckDestination(errcode.Create, tc.dest)
		if (err == nil) != tc.ok {
			t.Errorf("destination %q: err = %v, want ok = %v", tc.dest, err, tc.ok)
		}
	}
}

func TestCheckSubpath(t *testing.T) {
	for _, tc := range []struct {
		subpath string
		ok      bool
	}{
		{".", true},
		{"a/b", true},
		{"a/../b", true},
		{"/abs", false},
		{"..", false},
		{"../x", false},
		{"a/../../x", false},
	} {
		err := vfolderautomount.CheckSubpath(errcode.Create, tc.subpath)
		if (err == nil) != tc.ok {
			t.Errorf("subpath %q: err = %v, want ok = %v", tc.subpath, err, tc.ok)
		}
	}
}

func TestCreateInputNeedsOneScope(t *testing.T) {
	project := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	base := vfolderautomount.CreateInput{MountDestination: "data", MountPermission: vfolderautomount.MountReadOnly}
	for name, in := range map[string]vfolderautomount.CreateInput{
		"none": base,
		"both": {ProjectID: &project, UserID: &user, MountDestination: "data", MountPermission: vfolderautomount.MountReadOnly},
	} {
		if err := in.Validate(); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	base.ProjectID = &project
	if err := base.Validate(); err != nil {
		t.Errorf("a project scope: %v", err)
	}
	if got := base.SubpathValue(); got != vfolderautomount.DefaultSubpath {
		t.Errorf("subpath = %q, want %q", got, vfolderautomount.DefaultSubpath)
	}
}

func TestMountPermissionNames(t *testing.T) {
	for name, want := range map[string]vfolderautomount.MountPermission{
		"read_only": vfolderautomount.MountReadOnly, "READ_WRITE": vfolderautomount.MountReadWrite,
	} {
		if got, ok := vfolderautomount.MountPermissionOf(name); !ok || got != want {
			t.Errorf("%s = %q, %v", name, got, ok)
		}
	}
	if _, ok := vfolderautomount.MountPermissionOf("none"); ok {
		t.Error("none is not a permission of an auto mount")
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := entity.NewID[entity.VFolderAutoMountKind](uuid.Must(uuid.NewV7()))
	if err := vfolderautomount.ValidateBulkIDs(errcode.Update, nil); err == nil {
		t.Error("no id: want an error")
	}
	if err := vfolderautomount.ValidateBulkIDs(errcode.Update, []entity.VFolderAutoMountID{id, id}); err == nil {
		t.Error("a repeated id: want an error")
	}
	if err := vfolderautomount.ValidateBulkIDs(errcode.Update, []entity.VFolderAutoMountID{id}); err != nil {
		t.Errorf("one id: %v", err)
	}
}
