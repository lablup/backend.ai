package resolver_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/storagevolumeapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
)

// usableOps answers BulkGetUsable only: a read through BulkGet, the READ of the volume itself,
// would call the nil embedded Ops and panic.
type usableOps struct {
	storagevolumeapi.Ops
	usable map[entity.StorageVolumeID]string
}

func (o usableOps) BulkGetUsable(_ context.Context, ids []entity.StorageVolumeID) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error) {
	var out query.Partial[entity.StorageVolumeID, storagevolume.Volume]
	for _, id := range ids {
		if name, ok := o.usable[id]; ok {
			out.Successes = append(out.Successes, storagevolume.Volume{ID: id, Name: name})
		} else {
			out.Failed = append(out.Failed, query.Failure[entity.StorageVolumeID]{ID: id, Err: errcode.NewEntity(storagevolume.Type(), errcode.Read, errcode.Forbidden)})
		}
	}
	return out, nil
}

func TestVFolderStorageVolumeReadsAVolumeTheUserMayUse(t *testing.T) {
	usable, refused := entity.NewID[entity.StorageVolumeKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.StorageVolumeKind](uuid.Must(uuid.NewV7()))
	res := &resolver.Resolver{}
	res.UseStorageVolumes(usableOps{usable: map[entity.StorageVolumeID]string{usable: "vol"}})
	fr := res.VFolder()

	for _, c := range []struct {
		name string
		id   *uuid.UUID
		want string
	}{
		{"a volume the user may use", ptr(usable.UUID()), "vol"},
		{"a volume the user may not use", ptr(refused.UUID()), ""},
		{"a folder with no volume", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := fr.StorageVolume(t.Context(), &gen.VFolder{StorageVolumeID: c.id})
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case c.want == "" && got != nil:
				t.Errorf("storageVolume = %+v, want null", got)
			case c.want != "" && (got == nil || got.Name != c.want):
				t.Errorf("storageVolume = %+v, want the name %q", got, c.want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }
