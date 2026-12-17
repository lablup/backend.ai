package workersession_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// KernelRequests fills the registry of the image and the volume of a mount.
func TestKernelRequestsFillTheRegistryAndTheVolumeOfAMount(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "spec")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	var registry, volume, vfolder uuid.UUID
	volume = uuid.Must(uuid.NewV7())
	ctx := t.Context()
	err := e.Pool.QueryRow(ctx, `WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('spec', 'https://spec.example.com', 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id),
		i AS (INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
			SELECT 'spec', 'registry.example.com', 'lib', 'spec', 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n RETURNING id)
		UPDATE kernel_groups SET image_id = (SELECT id FROM i) WHERE session_id = $1
		RETURNING (SELECT id FROM r)`, id).Scan(&registry)
	if err != nil {
		t.Fatal(err)
	}
	vfolder = uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO vfolders (id, name, project_id, storage_volume_id, quota_scope_id, default_mount_permission, state)
			VALUES (@vfolder, 'v', @project, @volume, 'project:' || @project::text, 'rw', 'ready')`,
			pgx.NamedArgs{"vfolder": vfolder, "project": e.Project, "volume": volume})
		e.Exec(tx, `INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
			SELECT id, @vfolder, '.', '/home/work/data', 'rw' FROM kernel_groups WHERE session_id = @session`,
			pgx.NamedArgs{"vfolder": vfolder, "session": id})
	})
	got, err := newStore(t, e).KernelRequests(ctx, []entity.SessionID{sid(id)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].RegistryID == nil || got[0].RegistryID.UUID() != registry {
		t.Fatalf("requests = %+v, want one with the registry %s", got, registry)
	}
	if len(got[0].Mounts) != 1 || got[0].Mounts[0].VolumeID == nil || got[0].Mounts[0].VolumeID.UUID() != volume {
		t.Fatalf("mounts = %+v, want one on the volume %s", got[0].Mounts, volume)
	}
}
