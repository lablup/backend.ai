package deploymentstore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestAddRevisionDecidesTheMounts(t *testing.T) {
	ro, rw := deployment.MountReadOnly, deployment.MountReadWrite
	read, write := rbac.PermissionRead, rbac.PermissionRead|rbac.PermissionUpdate
	const (
		storage = "no storage policy"
		// gate is the refusal of the permission gate, which has no message.
		gate = "vfolder_update_forbidden"
	)
	for name, c := range map[string]struct {
		vfolder    rbac.Permission
		permission *string
		// cap is the mount policy of the user, empty for none.
		cap       string
		noStorage bool
		// stored is the permission the mount is stored with, empty for a refusal.
		stored  string
		refused string
	}{
		"rw with the READ only":             {vfolder: read, permission: &rw, refused: gate},
		"ro with the READ only":             {vfolder: read, permission: &ro, stored: ro},
		"rw above the mount policy":         {vfolder: write, permission: &rw, cap: ro, refused: "the mount permission of the user is read_only"},
		"rw with the UPDATE":                {vfolder: write, permission: &rw, stored: rw},
		"ro without the storage permission": {vfolder: read, noStorage: true, refused: storage},
		"rw without the storage permission": {vfolder: write, permission: &rw, noStorage: true, refused: storage},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			project := entity.NewID[entity.ProjectKind](e.project)
			image := e.image(t)
			folder := e.world().ModelFolder(t)
			created, err := e.store.Create(e.admin, deployment.CreateInput{
				ProjectID: project, ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
				Revision: deployment.RevisionInput{ImageID: &image}, Frontends: []deployment.FrontendInput{},
			})
			if err != nil {
				t.Fatal(err)
			}
			e.provisionIn(t, image.Runtime(), project.Runtime())
			e.provisionIn(t, folder.Runtime(), project.Runtime())
			userID := e.newUser(t)
			e.provision(t, entity.NewID[entity.UserKind](userID).Runtime())
			var grants []roleGrant
			for typ, p := range map[entity.Type]rbac.Permission{
				deployment.Type(): rbac.PermissionRead | rbac.PermissionUpdate, entity.ImageKind{}.Type(): rbac.PermissionRead,
				entity.VFolderKind{}.Type(): c.vfolder,
			} {
				grants = append(grants, roleGrant{ScopeType: entity.ProjectKind{}.Type(), ScopeID: e.project, On: typ, Perm: p})
			}
			user := e.userWithRole(t, userID, grants...)
			if c.cap != "" {
				e.exec(t, `INSERT INTO vfolder_user_mount_policies (vfolder_id, user_id, permission) VALUES ($1, $2, $3)`, folder.UUID(), userID, c.cap)
			}
			if c.noStorage {
				e.exec(t, `UPDATE storage_policies SET permissions = '{}'`)
			}

			destination := "/data"
			_, err = e.store.AddRevision(user, deployment.AddRevisionInput{DeploymentID: created.ID, Revision: deployment.RevisionInput{
				ImageID: &image, Mounts: []deployment.MountInput{{VFolderID: folder, Destination: &destination, Permission: c.permission}},
			}})
			revisions := e.count(t, `SELECT count(*) FROM deployment_revisions`)
			if c.stored == "" {
				if !errors.Is(err, errcode.Forbidden) || !strings.Contains(err.Error(), c.refused) {
					t.Fatalf("add = %v, want forbidden with %q", err, c.refused)
				}
				if revisions != 1 {
					t.Errorf("revisions = %d, want the first one only", revisions)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var stored string
			if err := e.pool.QueryRow(t.Context(), `SELECT mount_permission FROM deployment_revision_mounts WHERE vfolder_id = $1`, folder.UUID()).Scan(&stored); err != nil {
				t.Fatal(err)
			}
			if stored != c.stored {
				t.Errorf("stored permission = %q, want %q", stored, c.stored)
			}
		})
	}
}

// The model folder of a model deployment is decided like a mount.
func TestCreateModelDecidesTheModelFolderMount(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	rw := deployment.MountReadWrite
	in.Revision.ModelMount.Permission = &rw
	project := in.ProjectID.Runtime()
	folder := in.Revision.ModelMount.VFolderID
	e.provisionIn(t, in.Revision.ImageID.Runtime(), project)
	e.provisionIn(t, folder.Runtime(), project)
	grants := map[entity.Type]rbac.Permission{
		deployment.Type(): rbac.PermissionCreate, ingress.Kind{}.Type(): rbac.PermissionCreate,
		entity.ImageKind{}.Type(): rbac.PermissionRead, entity.VFolderKind{}.Type(): rbac.PermissionRead,
	}
	refused := func(text string) {
		t.Helper()
		_, err := e.store.CreateModel(e.grantedUser(t, grants), in, noFile())
		if !errors.Is(err, errcode.Forbidden) || !strings.Contains(err.Error(), text) {
			t.Fatalf("create model = %v, want forbidden with %q", err, text)
		}
		if n := e.count(t, `SELECT count(*) FROM deployment_revisions`); n != 0 {
			t.Errorf("revisions = %d, want none", n)
		}
	}
	// The refusal of the permission gate has no message.
	refused("vfolder_create_forbidden")

	grants[entity.VFolderKind{}.Type()] = rbac.PermissionRead | rbac.PermissionUpdate
	e.exec(t, `UPDATE vfolders SET default_mount_permission = 'ro' WHERE id = $1`, folder.UUID())
	refused("the mount permission of the user is read_only")

	e.exec(t, `UPDATE vfolders SET default_mount_permission = 'rw' WHERE id = $1`, folder.UUID())
	if _, err := e.store.CreateModel(e.grantedUser(t, grants), in, noFile()); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := e.pool.QueryRow(t.Context(), `SELECT model_mount_permission FROM model_revisions WHERE model_vfolder_id = $1`, folder.UUID()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != rw {
		t.Errorf("stored permission = %q, want %q", stored, rw)
	}
}

// A deployment group and an added component are refused a mount as the creation of a
// deployment is: above the level of the user, or where no storage policy lets the user mount.
func TestDeploymentGroupDecidesTheMounts(t *testing.T) {
	for name, c := range map[string]struct {
		// restrict takes the mount away, with folder as its argument.
		restrict string
		refused  string
	}{
		"above the level of the user": {`UPDATE vfolders SET default_mount_permission = 'ro' WHERE id = $1`, "the mount permission of the user is read_only"},
		"without a storage policy":    {`UPDATE storage_policies SET permissions = '{}' WHERE $1::uuid IS NOT NULL`, "no storage policy"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			project := entity.NewID[entity.ProjectKind](e.project).Runtime()
			folder := e.world().ModelFolder(t)
			e.provisionIn(t, folder.Runtime(), project)
			component := func(name string) deployment.DeploymentGroupComponentInput {
				rw, destination := deployment.MountReadWrite, "/data"
				out := e.plainComponent(t, name, []int32{8000})
				out.Create.Frontends = []deployment.FrontendInput{}
				out.Create.Revision.Mounts = []deployment.MountInput{{VFolderID: folder, Destination: &destination, Permission: &rw}}
				e.provisionIn(t, out.Create.Revision.ImageID.Runtime(), project)
				return out
			}
			user := e.grantedUser(t, map[entity.Type]rbac.Permission{
				deploymentgroup.Kind{}.Type(): rbac.PermissionCreate | rbac.PermissionUpdate, deployment.Type(): rbac.PermissionCreate,
				entity.ImageKind{}.Type(): rbac.PermissionRead, entity.VFolderKind{}.Type(): rbac.PermissionRead | rbac.PermissionUpdate,
			})
			group, err := e.store.CreateDeploymentGroup(user, e.groupOf(t, "allowed", component("web")), nil)
			if err != nil {
				t.Fatal(err)
			}
			e.setGroupState(t, group.ID, deployment.DeploymentGroupReady)
			e.exec(t, c.restrict, folder.UUID())

			refused := func(what string, err error) {
				t.Helper()
				if !errors.Is(err, errcode.Forbidden) || !strings.Contains(err.Error(), c.refused) {
					t.Errorf("%s = %v, want forbidden with %q", what, err, c.refused)
				}
			}
			_, err = e.store.CreateDeploymentGroup(user, e.groupOf(t, "refused", component("web")), nil)
			refused("create group", err)
			_, err = e.store.AddDeploymentGroupComponent(user,
				deployment.AddDeploymentGroupComponentInput{GroupID: group.ID, Component: component("more")}, deployment.ModelFile{})
			refused("add component", err)
			if n := e.count(t, `SELECT count(*) FROM deployment_group_components`); n != 1 {
				t.Errorf("components = %d, want the first one only", n)
			}
		})
	}
}
