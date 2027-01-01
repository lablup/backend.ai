package sessionstore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// mountCase is one create of a session of the user of the world, who holds the CREATE of the
// sessions, the READ of the image and the permission of vfolder on the vfolder.
type mountCase struct {
	// vfolder is the permission of the user on the vfolders of the project.
	vfolder rbac.Permission
	// forUser has a superadmin other than the user create the session for it.
	forUser bool
	// role is the system role of the user, empty for a plain user.
	role string
	// permission is what the create asks, nil for none.
	permission *string
	// cap is the mount policy of the user, empty for none.
	cap string
	// noStorage takes mount-in-session from every storage policy.
	noStorage bool
	// fromProfile has the session profile of the resource group fill in the mount.
	fromProfile bool
	// stored is the permission the mount is stored with, empty for a refusal.
	stored string
	// refused is a part of the text of the refusal.
	refused string
}

func TestCreateDecidesTheMounts(t *testing.T) {
	ro, rw, wd, none := "ro", "rw", "wd", "none"
	read, write := rbac.PermissionRead, rbac.PermissionRead|rbac.PermissionUpdate
	const (
		storage = "no storage policy"
		// gate is the refusal of the permission gate, which has no message.
		gate = "vfolder_create_forbidden"
		// noRead is the refusal of CheckMount for a user without the READ of the vfolder.
		noRead = "the mount permission of the user is none"
		// noUpdate is the refusal of a read write mount for a session user without the UPDATE.
		noUpdate = "the user of the session may not update it"
	)
	cases := map[string]mountCase{
		"rw with the READ only":               {vfolder: read, permission: &rw, refused: gate},
		"ro with the READ only":               {vfolder: read, permission: &ro, stored: ro},
		"no permission named is ro":           {vfolder: read, stored: ro},
		"rw above the mount policy":           {vfolder: write, permission: &rw, cap: ro, refused: "the mount permission of the user is read_only"},
		"ro at the mount policy":              {vfolder: write, permission: &ro, cap: ro, stored: ro},
		"rw with the UPDATE":                  {vfolder: write, permission: &rw, stored: rw},
		"ro without the storage permission":   {vfolder: read, permission: &ro, noStorage: true, refused: storage},
		"rw without the storage permission":   {vfolder: write, permission: &rw, noStorage: true, refused: storage},
		"profile rw with the READ only":       {vfolder: read, permission: &rw, fromProfile: true, refused: gate},
		"profile rw above the mount policy":   {vfolder: write, permission: &rw, fromProfile: true, cap: ro, refused: "read_only"},
		"profile rw with the UPDATE":          {vfolder: write, permission: &rw, fromProfile: true, stored: rw},
		"profile without the storage permits": {vfolder: read, permission: &ro, fromProfile: true, noStorage: true, refused: storage},
		"profile none":                        {vfolder: write, permission: &none, fromProfile: true, refused: `the permission "none" does not allow a mount`},
		"profile wd with the READ only":       {vfolder: read, permission: &wd, fromProfile: true, refused: gate},
		"profile wd with the UPDATE":          {vfolder: write, permission: &wd, fromProfile: true, stored: rw},
		"for a user at the ro mount policy":   {vfolder: read, forUser: true, permission: &rw, cap: ro, refused: "the mount permission of the user is read_only"},
		"for a user with the READ":            {vfolder: read, forUser: true, permission: &ro, stored: ro},
		"for a user without the READ":         {forUser: true, permission: &ro, refused: noRead},
		"rw for a user with the READ only":    {vfolder: read, forUser: true, permission: &rw, cap: rw, refused: noUpdate},
		"rw for a user with the UPDATE":       {vfolder: write, forUser: true, permission: &rw, stored: rw},
		"profile rw for a user with the READ": {vfolder: read, forUser: true, permission: &rw, fromProfile: true, refused: noUpdate},
		"rw for a monitor":                    {forUser: true, role: "monitor", permission: &rw, refused: noUpdate},
		"rw for a monitor with the UPDATE":    {vfolder: write, forUser: true, role: "monitor", permission: &rw, stored: rw},
		"rw for a superadmin without a grant": {forUser: true, role: "superadmin", permission: &rw, stored: rw},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) { runMountCase(t, c) })
	}
}

func runMountCase(t *testing.T, c mountCase) {
	t.Helper()
	e := newEnv(t)
	project := entity.NewID[entity.ProjectKind](e.Project).Runtime()
	var folder uuid.UUID
	e.Scan(t, &folder, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('data', @p1, '/mnt/vf', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, pgx.NamedArgs{"p1": e.Project})
	image := entity.NewID[entity.ImageKind](e.Image)
	provisionIn(t, e, image.Runtime(), project)
	provisionIn(t, e, entity.NewID[entity.VFolderKind](folder).Runtime(), project)
	grants := []seed.Grant{{On: session.Type(), Perm: rbac.PermissionCreate}, {On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead}}
	// A row of permissions holds one bit.
	for _, bit := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate} {
		if c.vfolder.Covers(bit) {
			grants = append(grants, seed.Grant{On: entity.VFolderKind{}.Type(), Perm: bit})
		}
	}
	seed.NewRole(t, e.Pool, seed.Role{Scope: project, Users: []entity.UserID{entity.NewID[entity.UserKind](e.User)}, Grants: grants})
	if c.cap != "" {
		e.Exec(t, `INSERT INTO vfolder_user_mount_policies (vfolder_id, user_id, permission) VALUES (@p1, @p2, @p3)`,
			pgx.NamedArgs{"p1": folder, "p2": e.User, "p3": c.cap})
	}
	if c.role != "" {
		e.Exec(t, `UPDATE users SET role = @p1 WHERE id = @p2`, pgx.NamedArgs{"p1": c.role, "p2": e.User})
	}
	if c.noStorage {
		e.Exec(t, `UPDATE storage_policies SET permissions = '{}'`)
	}
	kernel := session.KernelGroupInput{ImageID: &image, Resources: []session.SlotInput{slot("cpu", "1")}}
	if c.fromProfile {
		var profile uuid.UUID
		e.Scan(t, &profile, `INSERT INTO session_profiles (name, kernel_image_id) VALUES ('sp-mount', @p1) RETURNING id`, pgx.NamedArgs{"p1": e.Image})
		e.Exec(t, `INSERT INTO session_profile_mounts (session_profile_id, vfolder_id, mount_permission) VALUES (@p1, @p2, @p3)`,
			pgx.NamedArgs{"p1": profile, "p2": folder, "p3": c.permission})
		e.Exec(t, `UPDATE resource_groups SET session_profile_id = @p1 WHERE id = @p2`, pgx.NamedArgs{"p1": profile, "p2": e.Group})
	} else {
		kernel.Mounts = []session.MountInput{{VFolderID: entity.NewID[entity.VFolderKind](folder), Permission: c.permission}}
	}
	name := "mounts"
	in := session.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name,
		ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)), KernelGroup: kernel,
	}
	acting, user := userCtx(rbac.User, e.User)
	if c.forUser {
		acting, _ = userCtx(rbac.Superadmin, e.NewUser(t))
		in.UserID = &user
	}
	_, err := e.store.Create(acting, in)
	var sessions int
	var stored string
	if err := e.Pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions`).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if c.stored == "" {
		if !errors.Is(err, errcode.Forbidden) || !strings.Contains(err.Error(), c.refused) {
			t.Fatalf("create = %v, want forbidden with %q", err, c.refused)
		}
		if sessions != 0 {
			t.Errorf("sessions = %d, want none", sessions)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Pool.QueryRow(t.Context(), `SELECT mount_perm FROM kernel_group_vfolder_mounts WHERE vfolder_id = $1`, folder).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != c.stored {
		t.Errorf("stored permission = %q, want %q", stored, c.stored)
	}
}

func provisionIn(t *testing.T, e *env, id entity.RuntimeID, scopes ...entity.RuntimeID) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, id, scopes)
	})
	if err != nil {
		t.Fatal(err)
	}
}
