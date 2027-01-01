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
