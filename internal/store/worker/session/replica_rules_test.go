package workersession_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// exec runs a statement of a fixture on the database of the world.
func (w *replicaWorld) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := w.e.Pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// extraFolder adds a ready vfolder of the project and returns its id.
func (w *replicaWorld) extraFolder(t *testing.T, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := w.e.Pool.QueryRow(t.Context(), `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ($1, $2, '/mnt/x', 'user:x', 'general', false, 'rw', 'ready') RETURNING id`, name, w.e.Project).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// A rule of the session create that the request breaks refuses the replica and writes no session.
func TestReplicaSessionRefusalsOfTheOwnersAndTheResourceGroup(t *testing.T) {
	mount := func(w *replicaWorld, in *deployment.ReplicaSession, folders ...uuid.UUID) {
		dest := "/models"
		for _, f := range folders {
			id := entity.NewID[entity.VFolderKind](f)
			in.Mounts = append(in.Mounts, deployment.Mount{VFolderID: &id, Destination: &dest, Permission: "ro"})
		}
	}
	cases := []struct {
		name  string
		setup func(t *testing.T, w *replicaWorld, in *deployment.ReplicaSession)
		want  string
	}{
		{"an owner that is not ready", func(t *testing.T, w *replicaWorld, _ *deployment.ReplicaSession) {
			w.exec(t, `UPDATE users SET state = 'deleted', deleted_at = now() WHERE id = $1`, w.e.User)
		}, "owner"},
		{"a project that is not ready", func(t *testing.T, w *replicaWorld, _ *deployment.ReplicaSession) {
			w.exec(t, `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, w.e.Project)
		}, "project"},
		{"a project of another domain than the owner", func(t *testing.T, w *replicaWorld, _ *deployment.ReplicaSession) {
			other := uuid.Must(uuid.NewV7())
			w.exec(t, `INSERT INTO domains (id, name, state) VALUES ($1, $2, 'ready')`, other, "d-"+other.String())
			w.exec(t, `UPDATE projects SET domain_id = $2 WHERE id = $1`, w.e.Project, other)
		}, "project"},
		{"a domain that is not the one of the owner", func(t *testing.T, _ *replicaWorld, in *deployment.ReplicaSession) {
			in.DomainID = entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
		}, "owner"},
		{"a resource group that is not active", func(t *testing.T, w *replicaWorld, _ *deployment.ReplicaSession) {
			w.exec(t, `UPDATE resource_groups SET is_active = false WHERE id = $1`, w.group)
		}, "resource group"},
		{"a resource group the project may not use", func(t *testing.T, w *replicaWorld, _ *deployment.ReplicaSession) {
			w.exec(t, `DELETE FROM project_resource_group_relations WHERE project_id = $1`, w.e.Project)
		}, "resource group"},
		{"a resource group the domain may not use", func(t *testing.T, w *replicaWorld, _ *deployment.ReplicaSession) {
			w.exec(t, `DELETE FROM domain_resource_group_relations WHERE domain_id = $1`, w.e.Domain)
		}, "resource group"},
		{"an owner who left the project", func(t *testing.T, w *replicaWorld, _ *deployment.ReplicaSession) {
			w.exec(t, `DELETE FROM entity_memberships em USING virtual_entities pn, virtual_entities un
				WHERE em.virtual_entity_id = pn.id AND pn.entity_type = 'project' AND pn.entity_id = $1
				AND em.member_entity_id = un.id AND un.entity_type = 'user' AND un.entity_id = $2`, w.e.Project, w.e.User)
		}, "resource group"},
		{"a resource group that allows no inference session", func(t *testing.T, w *replicaWorld, _ *deployment.ReplicaSession) {
			w.exec(t, `UPDATE resource_groups SET allowed_session_types = '{interactive}' WHERE id = $1`, w.group)
		}, "inference"},
		{"two mounts on one destination", func(t *testing.T, w *replicaWorld, in *deployment.ReplicaSession) {
			mount(w, in, w.folder, w.extraFolder(t, "data"))
		}, "mount"},
		{"an option that is not known", func(_ *testing.T, _ *replicaWorld, in *deployment.ReplicaSession) {
			in.ResourceOpts = []byte(`{"swap":1}`)
		}, "swap"},
		{"a shmem that is not a size", func(_ *testing.T, _ *replicaWorld, in *deployment.ReplicaSession) {
			in.ResourceOpts = []byte(`{"shmem":"much"}`)
		}, "shmem"},
		{"a shmem as large as the memory", func(_ *testing.T, _ *replicaWorld, in *deployment.ReplicaSession) {
			in.ResourceOpts = []byte(`{"shmem":"1g"}`)
		}, "shmem"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newReplicaWorld(t)
			in := w.replica()
			c.setup(t, w, &in)
			res := w.create(t, in)
			if res.Rejected == "" || !strings.Contains(res.Rejected, c.want) {
				t.Errorf("rejected = %q, want a refusal that names %q", res.Rejected, c.want)
			}
			if n := w.count(t, `SELECT count(*) FROM sessions`); n != 0 {
				t.Errorf("%d sessions after the refusal, want none", n)
			}
		})
	}
}

// The shared memory of the resource options reaches the kernel group.
func TestReplicaSessionTakesTheSharedMemoryOfTheResourceOptions(t *testing.T) {
	w := newReplicaWorld(t)
	in := w.replica()
	in.ResourceOpts = []byte(`{"shmem":"64m"}`)
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	var shmem int64
	if err := w.e.Pool.QueryRow(t.Context(), `SELECT shmem FROM kernel_groups WHERE session_id = $1`, res.SessionID.UUID()).Scan(&shmem); err != nil || shmem != 64<<20 {
		t.Errorf("shmem = %d, %v, want 64 MiB", shmem, err)
	}
}

// A value the owner leaves open comes from the profiles in the order of the session create of the
// API: the personal values of the owner first, then the profile of the user, of the domain and of
// the resource group.
func TestReplicaSessionMergesTheProfilesInTheOrderOfTheAPI(t *testing.T) {
	w := newReplicaWorld(t)
	profile := func(uid, gid int) uuid.UUID {
		var id uuid.UUID
		if err := w.e.Pool.QueryRow(t.Context(), `INSERT INTO session_profiles (name, container_uid, container_main_gid) VALUES ('sp-'||gen_random_uuid()::text, $1, $2) RETURNING id`, uid, gid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	w.exec(t, `UPDATE domains SET session_profile_id = $2 WHERE id = $1`, w.e.Domain, profile(3000, 3001))
	w.exec(t, `UPDATE resource_groups SET session_profile_id = $2 WHERE id = $1`, w.group, profile(4000, 4001))
	uid := func() (int, int) {
		res := w.create(t, w.replica())
		if res.Rejected != "" {
			t.Fatalf("the session was refused: %s", res.Rejected)
		}
		var u, g int
		if err := w.e.Pool.QueryRow(t.Context(), `SELECT uid, main_gid FROM kernels WHERE session_id = $1`, res.SessionID.UUID()).Scan(&u, &g); err != nil {
			t.Fatal(err)
		}
		return u, g
	}
	if u, g := uid(); u != 3000 || g != 3001 {
		t.Errorf("uid, gid = %d, %d, want those of the profile of the domain before the resource group", u, g)
	}
	w.exec(t, `UPDATE users SET container_uid = 2000, container_main_gid = 2001 WHERE id = $1`, w.e.User)
	if u, g := uid(); u != 2000 || g != 2001 {
		t.Errorf("uid, gid = %d, %d, want the personal values of the owner before the profiles", u, g)
	}
	w.exec(t, `UPDATE projects SET session_profile_id = $2 WHERE id = $1`, w.e.Project, profile(1000, 1001))
	if u, g := uid(); u != 1000 || g != 1001 {
		t.Errorf("uid, gid = %d, %d, want the profile of the project before the owner", u, g)
	}
}

// The pending sessions of an owner count against its resource policy: the second session of a
// policy of one pending session is refused.
func TestReplicaSessionIsRefusedByThePendingLimitOfAPolicy(t *testing.T) {
	w := newReplicaWorld(t)
	w.exec(t, `UPDATE resource_policies SET max_pending_session_count = 1 WHERE id = (SELECT resource_policy_id FROM users WHERE id = $1)`, w.e.User)
	if res := w.create(t, w.replica()); res.Rejected != "" {
		t.Fatalf("the first session was refused: %s", res.Rejected)
	}
	res := w.create(t, w.replica())
	if res.Rejected == "" {
		t.Fatal("the second pending session was made over the policy")
	}
	if n := w.count(t, `SELECT count(*) FROM sessions`); n != 1 {
		t.Errorf("%d sessions, want only the first", n)
	}
}

// A session that mounts the `.local` folder of its project makes the user directory of the owner
// in it, writes its first history row and wakes the Machine of the user directories; a failed one
// is set back to creating unless its code is final.
func TestReplicaSessionMakesAndResetsTheUserDirectoriesOfItsMounts(t *testing.T) {
	w := newReplicaWorld(t)
	local := w.extraFolder(t, ".local")
	in := w.replica()
	dest := "/home/work/.local"
	id := entity.NewID[entity.VFolderKind](local)
	in.Mounts = []deployment.Mount{{VFolderID: &id, Destination: &dest, Permission: "rw"}}
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	if len(res.Wakes) != 1 || res.Wakes[0] != vfolder.UserDirectoryType() {
		t.Errorf("wakes = %v, want the user directories", res.Wakes)
	}
	state := func() (string, uuid.UUID) {
		var s string
		var d uuid.UUID
		if err := w.e.Pool.QueryRow(t.Context(), `SELECT state, id FROM vfolder_user_directories WHERE vfolder_id = $1 AND user_id = $2`, local, w.e.User).Scan(&s, &d); err != nil {
			t.Fatal(err)
		}
		return s, d
	}
	s, dir := state()
	if s != "creating" {
		t.Fatalf("user directory = %s, want creating", s)
	}
	if n := w.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1 AND to_state = 'creating'`, dir); n != 1 {
		t.Errorf("%d history rows of the user directory, want 1", n)
	}
	w.exec(t, `UPDATE vfolder_user_directories SET state = 'failed', failure_code = 'storage_unreachable' WHERE id = $1`, dir)
	in.ReplicaID = w.replica().ReplicaID
	if res := w.create(t, in); res.Rejected != "" || len(res.Wakes) != 1 {
		t.Fatalf("the second session = %+v", res)
	}
	if s, _ := state(); s != "creating" {
		t.Errorf("a failed user directory = %s, want it set back to creating", s)
	}
	if n := w.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1 AND phase = $2 AND from_state = 'failed' AND to_state = 'creating'`, dir, vfolder.PhaseResetUserDirectory); n != 1 {
		t.Errorf("%d history rows of the reset, want 1", n)
	}
	w.exec(t, `UPDATE vfolder_user_directories SET state = 'failed', failure_code = $2 WHERE id = $1`, dir, vfolder.CodeVFolderFailed)
	in.ReplicaID = w.replica().ReplicaID
	if res := w.create(t, in); res.Rejected != "" {
		t.Fatalf("the third session was refused: %s", res.Rejected)
	}
	if s, _ := state(); s != "failed" {
		t.Errorf("a user directory with a final code = %s, want it left failed", s)
	}
}
