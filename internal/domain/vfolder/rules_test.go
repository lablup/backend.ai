package vfolder_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func TestCheckName(t *testing.T) {
	for _, tc := range []struct {
		name string
		ok   bool
	}{
		{"data", true},
		{"my.data", true},
		{"", false},
		{strings.Repeat("a", vfolder.MaxNameLength), true},
		{strings.Repeat("a", vfolder.MaxNameLength+1), false},
		{".bashrc", false},
		{".zshrc", false},
		{".ssh", false},
		{".zsh_profile", false},
		{".jupyter", false},
		{"/tmp", false},
	} {
		err := vfolder.CheckName(errcode.Create, tc.name)
		if (err == nil) != tc.ok {
			t.Errorf("CheckName(%q) = %v, want ok = %v", tc.name, err, tc.ok)
		}
	}
}

func TestDefaultPermission(t *testing.T) {
	ro, rw := vfolder.MountReadOnly, vfolder.MountReadWrite
	for name, tc := range map[string]struct {
		given, profile      *vfolder.MountPermission
		personal, modelSite bool
		want                vfolder.MountPermission
	}{
		"given wins over the profile":   {&rw, &ro, false, false, vfolder.MountReadWrite},
		"the profile":                   {nil, &ro, false, false, vfolder.MountReadOnly},
		"a personal vfolder has none":   {nil, nil, true, false, vfolder.MountNone},
		"a project vfolder is writable": {nil, nil, false, false, vfolder.MountReadWrite},
		"the model store is read only":  {&rw, nil, false, true, vfolder.MountReadOnly},
	} {
		if got := vfolder.DefaultPermission(tc.given, tc.profile, tc.personal, tc.modelSite); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestQuotaScopeIDIsTheUserOfAPersonalProject(t *testing.T) {
	project := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	if got := vfolder.QuotaScopeID(&user, project); got != "user:"+user.UUID().String() {
		t.Errorf("personal = %q", got)
	}
	if got := vfolder.QuotaScopeID(nil, project); got != "project:"+project.UUID().String() {
		t.Errorf("project = %q", got)
	}
}

func TestMountPermissionNames(t *testing.T) {
	for _, p := range []vfolder.MountPermission{vfolder.MountNone, vfolder.MountReadOnly, vfolder.MountReadWrite} {
		for _, name := range []string{p.Name(), strings.ToUpper(p.Name())} {
			if got, ok := vfolder.MountPermissionOf(name); !ok || got != p {
				t.Errorf("MountPermissionOf(%q) = %q, %v", name, got, ok)
			}
		}
	}
	if _, ok := vfolder.MountPermissionOf("ro"); ok {
		t.Error("ro is the stored value, not a name of the enum")
	}
	if vfolder.MountReadWrite.Rank() <= vfolder.MountReadOnly.Rank() || vfolder.MountReadOnly.Rank() <= vfolder.MountNone.Rank() {
		t.Error("the ranks are not ordered")
	}
}

func TestUpdateInputRejectsNothingToChange(t *testing.T) {
	if err := (vfolder.UpdateInput{}).Validate(); err == nil {
		t.Error("an empty update: want an error")
	}
	if err := (vfolder.UpdateInput{Name: patch.Set("new")}).Validate(); err != nil {
		t.Errorf("a name: %v", err)
	}
}

func TestCheckUpdatableAcceptsReadyAndFailed(t *testing.T) {
	for state, ok := range map[lifecycle.State]bool{
		lifecycle.StateReady: true, vfolder.StateFailed: true, vfolder.StateCreating: false,
		lifecycle.StateDeleted: false, lifecycle.StatePurging: false,
	} {
		if err := vfolder.CheckUpdatable(state); (err == nil) != ok {
			t.Errorf("CheckUpdatable(%s) = %v, want ok = %v", state, err, ok)
		}
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	if err := vfolder.ValidateBulkIDs(errcode.SoftDelete, nil); err == nil {
		t.Error("no id: want an error")
	}
	if err := vfolder.ValidateBulkIDs(errcode.SoftDelete, []entity.VFolderID{id, id}); err == nil {
		t.Error("a vfolder twice: want an error")
	}
	if err := vfolder.ValidateBulkIDs(errcode.SoftDelete, []entity.VFolderID{id}); err != nil {
		t.Errorf("one id: %v", err)
	}
}

func TestTransitionsAreDeclaredOnce(t *testing.T) {
	seen := map[string]bool{}
	for _, tr := range vfolder.Transitions() {
		key := tr.Phase + "/" + string(tr.From)
		if seen[key] {
			t.Errorf("%s declared twice", key)
		}
		seen[key] = true
	}
}
