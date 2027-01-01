package vfolder_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func TestCheckMount(t *testing.T) {
	none, ro, rw := vfolder.MountNone, vfolder.MountReadOnly, vfolder.MountReadWrite
	const (
		level   = "the mount permission of the user"
		storage = "no storage policy"
		value   = "does not allow a mount"
	)
	id := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	cases := map[string]struct {
		access    vfolder.MountAccess
		requested vfolder.MountPermission
		refused   string
	}{
		"ro at a ro default":                {vfolder.MountAccess{Readable: true, Default: ro, StorageAllowed: true}, ro, ""},
		"rw at a rw default":                {vfolder.MountAccess{Readable: true, Default: rw, StorageAllowed: true}, rw, ""},
		"rw above a ro default":             {vfolder.MountAccess{Readable: true, Default: ro, StorageAllowed: true}, rw, level},
		"ro without the read":               {vfolder.MountAccess{Default: rw, StorageAllowed: true}, ro, level},
		"ro at a none default":              {vfolder.MountAccess{Readable: true, Default: none, StorageAllowed: true}, ro, level},
		"the owner mounts rw":               {vfolder.MountAccess{Readable: true, PersonalOwner: true, Default: none, StorageAllowed: true}, rw, ""},
		"the owner without the read":        {vfolder.MountAccess{PersonalOwner: true, Default: rw, StorageAllowed: true}, ro, level},
		"a ro policy over a rw default":     {vfolder.MountAccess{Readable: true, Policy: &ro, Default: rw, StorageAllowed: true}, rw, level},
		"a rw policy over a ro default":     {vfolder.MountAccess{Readable: true, Policy: &rw, Default: ro, StorageAllowed: true}, rw, ""},
		"a none policy refuses ro":          {vfolder.MountAccess{Readable: true, Policy: &none, Default: rw, StorageAllowed: true}, ro, level},
		"ro without the storage permission": {vfolder.MountAccess{Readable: true, Default: rw}, ro, storage},
		"rw without the storage permission": {vfolder.MountAccess{Readable: true, Default: rw}, rw, storage},
		"none is not a mount":               {vfolder.MountAccess{Readable: true, Default: rw, StorageAllowed: true}, none, value},
		"wd as it is is refused":            {vfolder.MountAccess{Readable: true, Default: rw, StorageAllowed: true}, "wd", value},
		"an unknown value is not a mount":   {vfolder.MountAccess{Readable: true, Default: rw, StorageAllowed: true}, "rx", value},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := vfolder.CheckMount(errcode.Create, id, c.requested, c.access)
			if c.refused == "" {
				if err != nil {
					t.Fatalf("CheckMount = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, errcode.Forbidden) || !strings.Contains(err.Error(), c.refused) || !strings.Contains(err.Error(), id.String()) {
				t.Fatalf("CheckMount = %v, want forbidden for %q naming the vfolder", err, c.refused)
			}
		})
	}
}

func TestRequestedMountPermission(t *testing.T) {
	for name, c := range map[string]struct {
		asked *string
		want  vfolder.MountPermission
		// mounts is whether CheckMount takes the result at a rw default.
		mounts bool
	}{
		"not asked is ro": {nil, vfolder.MountReadOnly, true},
		"ro":              {new("ro"), vfolder.MountReadOnly, true},
		"rw":              {new("rw"), vfolder.MountReadWrite, true},
		"wd is rw":        {new("wd"), vfolder.MountReadWrite, true},
		"none":            {new("none"), vfolder.MountNone, false},
		"unknown":         {new("rx"), "rx", false},
		"empty":           {new(""), "", false},
	} {
		t.Run(name, func(t *testing.T) {
			got := vfolder.RequestedMountPermission(c.asked)
			if got != c.want {
				t.Fatalf("RequestedMountPermission = %q, want %q", got, c.want)
			}
			access := vfolder.MountAccess{Readable: true, Default: vfolder.MountReadWrite, StorageAllowed: true}
			id := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
			if err := vfolder.CheckMount(errcode.Create, id, got, access); (err == nil) != c.mounts {
				t.Fatalf("CheckMount = %v, want mounted %v", err, c.mounts)
			}
		})
	}
}
