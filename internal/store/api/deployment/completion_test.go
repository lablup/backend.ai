package deploymentstore_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// projectProfile gives the project a session profile with an environment variable, a
// bootstrap script, a shared memory of 0, a uid and a read only mount of folder.
func (e *env) projectProfile(t *testing.T, folder entity.VFolderID) {
	t.Helper()
	e.exec(t, `WITH p AS (
		INSERT INTO session_profiles (name, container_uid, container_main_gid, kernel_environ, kernel_bootstrap_script, kernel_shared_memory)
		VALUES ('completion', 2000, 3000, '{"FROM_PROFILE":"1"}', repeat('a', 20000), 0) RETURNING id),
		m AS (INSERT INTO session_profile_mounts (session_profile_id, vfolder_id) SELECT id, $2 FROM p)
		UPDATE projects SET session_profile_id = p.id FROM p WHERE projects.id = $1`, e.project, folder.UUID())
}

// created creates a deployment of image with the mounts of the request.
func (e *env) created(t *testing.T, name string, image entity.ImageID, mounts ...deployment.MountInput) entity.DeploymentID {
	t.Helper()
	d, err := e.store.Create(e.admin, deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: name,
		Revision: deployment.RevisionInput{ImageID: &image, Mounts: mounts}, Frontends: []deployment.FrontendInput{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return d.ID
}

func TestACreatedRevisionHoldsTheValuesOfTheProfiles(t *testing.T) {
	e := newEnv(t)
	folder := e.world().ModelFolder(t)
	e.projectProfile(t, folder)
	id := e.created(t, "web", e.image(t))

	var complete, command, environ, shmem, script, mount bool
	if err := e.pool.QueryRow(t.Context(), `SELECT content_complete AND container_uid = 2000 AND container_main_gid = 3000,
		image_command IS NULL, environ ->> 'FROM_PROFILE' = '1', resource_opts -> 'shmem' = '"0"'::jsonb, length(bootstrap_script) = 20000,
		EXISTS (SELECT 1 FROM deployment_revision_mounts m WHERE m.deployment_revision_id = r.id AND m.vfolder_id = $2
			AND m.mount_permission = 'ro' AND m.mount_destination LIKE '/home/work/model%')
		FROM deployment_revisions r WHERE deployment_id = $1`, id.UUID(), folder.UUID()).Scan(&complete, &command, &environ, &shmem, &script, &mount); err != nil {
		t.Fatal(err)
	}
	if !complete || !command || !environ || !shmem || !script || !mount {
		t.Errorf("complete, unknown command, environ, shmem, script, mount = %v %v %v %v %v %v", complete, command, environ, shmem, script, mount)
	}
}

// The paths of a profile mount have no length limit, so the revision holds longer ones than a
// request gives.
func TestACreatedRevisionHoldsTheLongMountPathsOfAProfile(t *testing.T) {
	e := newEnv(t)
	folder := e.world().ModelFolder(t)
	e.projectProfile(t, folder)
	e.exec(t, `UPDATE session_profile_mounts SET mount_destination = '/' || repeat('d', 1500), subpath = repeat('s', 1500)`)
	id := e.created(t, "web", e.image(t))
	if n := e.count(t, `SELECT count(*) FROM deployment_revision_mounts m JOIN deployment_revisions r ON r.id = m.deployment_revision_id
		WHERE r.deployment_id = $1 AND length(m.mount_destination) = 1501 AND length(m.subpath) = 1500`, id.UUID()); n != 1 {
		t.Errorf("%d mounts with the long paths, want 1", n)
	}
}

// An image with neither an ENTRYPOINT nor a CMD is not one whose command is unknown.
func TestACreatedRevisionHoldsTheEmptyCommandOfItsImage(t *testing.T) {
	e := newEnv(t)
	image := e.image(t)
	e.exec(t, `UPDATE images SET entrypoint = '{}', cmd = '{}' WHERE id = $1`, image.UUID())
	id := e.created(t, "web", image)
	var empty bool
	if err := e.pool.QueryRow(t.Context(), `SELECT image_command IS NOT NULL AND cardinality(image_command) = 0 FROM deployment_revisions
		WHERE deployment_id = $1`, id.UUID()).Scan(&empty); err != nil {
		t.Fatal(err)
	}
	if !empty {
		t.Error("image_command is not an empty array")
	}
}

func TestAddRevisionDecidesTheMountsOfTheProfiles(t *testing.T) {
	e := newEnv(t)
	project := entity.NewID[entity.ProjectKind](e.project)
	image := e.image(t)
	shared, own := e.world().ModelFolder(t), e.world().ModelFolder(t)
	id := e.created(t, "web", image)
	e.projectProfile(t, shared)
	e.provisionIn(t, image.Runtime(), project.Runtime())
	e.provisionIn(t, own.Runtime(), project.Runtime())
	// The user holds the READ of own, and nothing of shared.
	e.provision(t, shared.Runtime())
	userID := e.newUser(t)
	e.provision(t, entity.NewID[entity.UserKind](userID).Runtime())
	var grants []roleGrant
	for typ, p := range map[entity.Type]rbac.Permission{
		deployment.Type(): rbac.PermissionRead | rbac.PermissionUpdate, entity.ImageKind{}.Type(): rbac.PermissionRead,
		entity.VFolderKind{}.Type(): rbac.PermissionRead,
	} {
		grants = append(grants, roleGrant{ScopeType: entity.ProjectKind{}.Type(), ScopeID: e.project, On: typ, Perm: p})
	}
	user := e.userWithRole(t, userID, grants...)
	add := func(mounts ...deployment.MountInput) error {
		_, err := e.store.AddRevision(user, deployment.AddRevisionInput{DeploymentID: id, Revision: deployment.RevisionInput{ImageID: &image, Mounts: mounts}})
		return err
	}

	refusal := "vfolder " + shared.UUID().String() + " of a session profile: the user may not read it"
	if err := add(); !errors.Is(err, errcode.Forbidden) || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("add = %v, want forbidden with %q", err, refusal)
	}
	destination := "/data"
	if err := add(deployment.MountInput{VFolderID: own, Destination: &destination}); err != nil {
		t.Fatal(err)
	}
	var mounted []string
	if err := e.pool.QueryRow(t.Context(), `SELECT array_agg(m.vfolder_id::text) FROM deployment_revision_mounts m
		JOIN deployment_revisions r ON r.id = m.deployment_revision_id WHERE r.deployment_id = $1 AND r.revision_number = 2`, id.UUID()).Scan(&mounted); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(mounted, []string{own.UUID().String()}) {
		t.Errorf("mounts = %v, want those of the request", mounted)
	}
}

// A required slot a profile asks as 0 is refused at the creation, as one of the request is. A
// GPU of 0 is refused too, though the conversion drops it.
func TestACreateWithAProfileThatAsksARequiredSlotAsZeroIsRefused(t *testing.T) {
	for name, slot := range map[string]string{"memory": "mem", "GPU memory": "cuda.mem"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type, required) VALUES ($1, 'bytes', true)
				ON CONFLICT (slot_name) DO UPDATE SET required = true, enabled = true`, slot)
			e.exec(t, `INSERT INTO session_profiles (name) VALUES ('zero')`)
			e.exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity)
				SELECT p.id, t.id, 0 FROM session_profiles p, resource_slot_types t WHERE p.name = 'zero' AND t.slot_name = $1`, slot)
			e.exec(t, `UPDATE projects SET session_profile_id = (SELECT id FROM session_profiles WHERE name = 'zero') WHERE id = $1`, e.project)
			image := e.image(t)
			_, err := e.store.Create(e.admin, deployment.CreateInput{
				ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
				Revision: deployment.RevisionInput{ImageID: &image}, Frontends: []deployment.FrontendInput{},
			})
			if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "required resource slot "+slot) {
				t.Fatalf("create = %v, want the refusal of the required slot", err)
			}
			if n := e.count(t, `SELECT count(*) FROM deployment_revisions`); n != 0 {
				t.Errorf("revisions = %d, want none", n)
			}
		})
	}
}
