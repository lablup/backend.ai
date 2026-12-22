package vfolderstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	vfolderstore "github.com/lablup/backend.ai/internal/store/api/vfolder"
)

func grantOf(t *testing.T, ops ...string) vfolder.FileGrant {
	t.Helper()
	g, err := vfolder.FileTokenInput{Operations: ops}.Validate()
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// readyFileVFolder makes a ready vfolder in the general project.
func (w world) readyFileVFolder(t *testing.T, s *vfolderstore.Store) (vfolder.VFolder, uuid.UUID) {
	t.Helper()
	_, vol := w.addGroup(t)
	v, err := s.Create(w.admin, vfolder.CreateInput{Name: "files-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol)})
	if err != nil {
		t.Fatal(err)
	}
	w.exec(t, `UPDATE vfolders SET state = 'ready' WHERE id = $1`, v.ID.UUID())
	return v, vol
}

// allowFiles sets the permissions of the storage policy of the user.
func (w world) allowFiles(t *testing.T, user entity.UserID, perms ...string) {
	t.Helper()
	w.exec(t, `UPDATE storage_policies SET permissions = $2::varchar[] WHERE id = (SELECT storage_policy_id FROM users WHERE id = $1)`, user.UUID(), perms)
}

func TestFileTargetGatesTheReadAndTheWriteOfTheVFolder(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, _ := w.readyFileVFolder(t, s)
	reader, writer, writeOnly := w.addUser(t), w.addUser(t), w.addUser(t)
	for _, u := range []entity.UserID{reader, writer, writeOnly} {
		w.allowFiles(t, u, "upload-file", "download-file", "modify-vfolder")
	}
	w.grantIn(t, reader, w.project.Runtime(), rbac.PermissionRead)
	w.grantIn(t, writer, w.project.Runtime(), rbac.PermissionRead|rbac.PermissionUpdate)
	w.grantIn(t, writeOnly, w.project.Runtime(), rbac.PermissionUpdate)

	got, err := s.FileTarget(userCtx(reader), v.ID, grantOf(t, "download", "list"))
	if err != nil {
		t.Fatalf("the reader reads: %v", err)
	}
	if got.VFolderID != v.ID || got.VolumeName == "" || got.QuotaScopeID != v.QuotaScopeID || got.RelativePath != "" {
		t.Errorf("target = %+v", got)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE vfolders SET relative_path = 'ab/cd/y' WHERE id = $1", v.ID); err != nil {
		t.Fatal(err)
	}
	stored, err := s.FileTarget(userCtx(reader), v.ID, grantOf(t, "download"))
	if err != nil || stored.RelativePath != "ab/cd/y" {
		t.Errorf("target of a stored folder = %+v (%v)", stored, err)
	}
	if _, err := s.FileTarget(userCtx(reader), v.ID, grantOf(t, "upload")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("the reader uploads: %v, want forbidden", err)
	}
	if _, err := s.FileTarget(userCtx(writer), v.ID, grantOf(t, "upload", "download")); err != nil {
		t.Errorf("the writer uploads and downloads in one request: %v", err)
	}
	if _, err := s.FileTarget(userCtx(writeOnly), v.ID, grantOf(t, "upload")); err != nil {
		t.Errorf("the user with the UPDATE only uploads: %v", err)
	}
	if _, err := s.FileTarget(userCtx(writeOnly), v.ID, grantOf(t, "upload", "download")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("the user with the UPDATE only reads and writes in one request: %v, want forbidden", err)
	}
}

func TestFileTargetNeedsTheStoragePolicyOfTheOperation(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, _ := w.readyFileVFolder(t, s)
	user := w.addUser(t)
	w.grantIn(t, user, w.project.Runtime(), rbac.PermissionRead|rbac.PermissionUpdate)
	ctx := userCtx(user)

	if _, err := s.FileTarget(ctx, v.ID, grantOf(t, "list")); err != nil {
		t.Errorf("a list needs no storage policy permission: %v", err)
	}
	for _, op := range []string{"upload", "download", "mkdir", "rename", "delete"} {
		if _, err := s.FileTarget(ctx, v.ID, grantOf(t, op)); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("%s with no storage policy permission: %v, want forbidden", op, err)
		}
	}
	w.allowFiles(t, user, "download-file")
	if _, err := s.FileTarget(ctx, v.ID, grantOf(t, "download")); err != nil {
		t.Errorf("download with download-file: %v", err)
	}
	if _, err := s.FileTarget(ctx, v.ID, grantOf(t, "download", "upload")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("upload without upload-file: %v, want forbidden", err)
	}
	w.allowFiles(t, user, "modify-vfolder")
	for _, op := range []string{"mkdir", "rename", "delete"} {
		if _, err := s.FileTarget(ctx, v.ID, grantOf(t, op)); err != nil {
			t.Errorf("%s with modify-vfolder: %v", op, err)
		}
	}
}

func TestFileTargetAnswersAnUnknownVFolderAsGetDoes(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, _ := w.readyFileVFolder(t, s)
	user := w.addUser(t)
	w.allowFiles(t, user, "download-file")
	missing := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))

	for name, c := range map[string]struct {
		ctx context.Context
		id  entity.VFolderID
	}{
		"admin, no such vfolder": {w.admin, missing},
		"user, no such vfolder":  {userCtx(user), missing},
		"user without a role":    {userCtx(user), v.ID},
	} {
		_, getErr := s.Get(c.ctx, c.id)
		_, fileErr := s.FileTarget(c.ctx, c.id, grantOf(t, "download"))
		getKind, _ := errcode.KindOf(getErr)
		fileKind, ok := errcode.KindOf(fileErr)
		if !ok || fileKind != getKind {
			t.Errorf("%s: FileTarget %v, Get %v", name, fileErr, getErr)
		}
	}
}

func TestFileTargetRefusesAVFolderThatIsNotReady(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	v, err := s.Create(w.admin, vfolder.CreateInput{Name: "files-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.FileTarget(w.admin, v.ID, grantOf(t, "list")); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a vfolder that is creating: %v, want a conflict", err)
	}
	w.exec(t, `UPDATE vfolders SET state = 'deleted', deleted_at = now() WHERE id = $1`, v.ID.UUID())
	if _, err := s.FileTarget(w.admin, v.ID, grantOf(t, "list")); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a vfolder that is deleted: %v, want a conflict", err)
	}
}

func TestFileTargetRefusesAVFolderUnderAPurgeRequest(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, _ := w.readyFileVFolder(t, s)
	if _, err := s.FileTarget(w.admin, v.ID, grantOf(t, "list")); err != nil {
		t.Fatalf("a ready vfolder: %v", err)
	}
	w.exec(t, `UPDATE vfolders SET desired_state = 'purged' WHERE id = $1`, v.ID.UUID())
	if _, err := s.FileTarget(w.admin, v.ID, grantOf(t, "list")); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a ready vfolder under a purge request: %v, want a conflict", err)
	}
}

func TestFileTargetRefusesADeletedVolume(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, vol := w.readyFileVFolder(t, s)
	w.exec(t, `UPDATE storage_volumes SET state = 'deleted', deleted_at = now() WHERE id = $1`, vol)
	if _, err := s.FileTarget(w.admin, v.ID, grantOf(t, "list")); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a vfolder on a deleted volume: %v, want a conflict", err)
	}
}

// virtualOf returns the virtual entity of an entity, made when it does not exist.
func (w world) virtualOf(t *testing.T, typ string, id uuid.UUID) uuid.UUID {
	t.Helper()
	var v uuid.UUID
	err := w.pool.QueryRow(t.Context(), `SELECT id FROM virtual_entities WHERE entity_type = $1 AND entity_id = $2`, typ, id).Scan(&v)
	if err == nil {
		return v
	}
	if err := w.pool.QueryRow(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, typ, id).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// joinProject makes the user a member of the project.
func (w world) joinProject(t *testing.T, user entity.UserID, project entity.ProjectID) {
	t.Helper()
	w.exec(t, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false)`,
		w.virtualOf(t, "project", project.UUID()), w.virtualOf(t, "user", user.UUID()))
}

// allowFilesInProject sets the permissions of the storage policy of the project.
func (w world) allowFilesInProject(t *testing.T, project entity.ProjectID, perms ...string) {
	t.Helper()
	w.exec(t, `UPDATE projects SET storage_policy_id = $2 WHERE id = $1`, project.UUID(), w.policyOf(t, perms...))
}

func TestFileTargetReadsThePolicyOfTheRequestingUserNotTheOwner(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	owner, other := w.addUser(t), w.addUser(t)
	ownerID := owner.UUID()
	personal := w.addProject(t, "personal", &ownerID)
	v, err := s.Create(w.admin, vfolder.CreateInput{Name: "mine-" + suffix(), ProjectID: &personal, StorageVolumeID: volumeID(vol)})
	if err != nil {
		t.Fatal(err)
	}
	w.exec(t, `UPDATE vfolders SET state = 'ready' WHERE id = $1`, v.ID.UUID())
	w.allowFiles(t, owner, "download-file")
	w.grantIn(t, other, personal.Runtime(), rbac.PermissionRead)

	if _, err := s.FileTarget(userCtx(other), v.ID, grantOf(t, "download")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("the owner alone holds download-file: %v, want forbidden", err)
	}
	w.allowFiles(t, other, "download-file")
	if _, err := s.FileTarget(userCtx(other), v.ID, grantOf(t, "download")); err != nil {
		t.Errorf("the requesting user holds download-file: %v", err)
	}
}

func TestFileTargetReadsThePoliciesOfTheProjectsOfTheUser(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, _ := w.readyFileVFolder(t, s)
	user := w.addUser(t)
	w.grantIn(t, user, w.project.Runtime(), rbac.PermissionRead)
	elsewhere := w.addProject(t, "general", nil)
	w.allowFilesInProject(t, elsewhere, "download-file")

	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "download")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a project the user is not a member of: %v, want forbidden", err)
	}
	w.joinProject(t, user, elsewhere)
	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "download")); err != nil {
		t.Errorf("the policy of another project of the user: %v", err)
	}
	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "upload")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a permission no policy holds: %v, want forbidden", err)
	}
}

// policyOf makes a storage policy that holds the permissions.
func (w world) policyOf(t *testing.T, perms ...string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `INSERT INTO storage_policies (name, permissions) VALUES ('p-'||$1::text, $2::varchar[]) RETURNING id`, suffix(), perms).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (w world) groupOfVolume(t *testing.T, volume uuid.UUID) uuid.UUID {
	t.Helper()
	var g uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT storage_group_id FROM storage_volumes WHERE id = $1`, volume).Scan(&g); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestFileTargetIgnoresAProjectOrADomainThatIsNotReady(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, _ := w.readyFileVFolder(t, s)
	user := w.addUser(t)
	w.grantIn(t, user, w.project.Runtime(), rbac.PermissionRead)
	elsewhere := w.addProject(t, "general", nil)
	w.allowFilesInProject(t, elsewhere, "download-file")
	w.joinProject(t, user, elsewhere)
	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "download")); err != nil {
		t.Fatalf("a project that is ready: %v", err)
	}
	w.exec(t, `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, elsewhere.UUID())
	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "download")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a project that is deleted: %v, want forbidden", err)
	}
	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "list")); err != nil {
		t.Errorf("a list needs no storage policy, so the deleted project alone does not refuse it: %v", err)
	}

	w.exec(t, `UPDATE storage_policies SET permissions = '{download-file}' WHERE id = $1`, w.policy)
	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "download")); err != nil {
		t.Fatalf("a domain that is ready: %v", err)
	}
	w.exec(t, `UPDATE domains SET state = 'deleted', deleted_at = now() WHERE id = $1`, w.domain)
	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "list")); err != nil {
		t.Fatalf("a list needs no storage policy, so the deleted domain alone does not refuse it: %v", err)
	}
	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "download")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a domain that is deleted: %v, want forbidden", err)
	}
}

func TestFileTargetReadsTheAssignmentsOnTheStorageGroupOfTheVolume(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, vol := w.readyFileVFolder(t, s)
	group := w.groupOfVolume(t, vol)
	otherGroup, _ := w.addGroup(t)
	user := w.addUser(t)
	w.grantIn(t, user, w.project.Runtime(), rbac.PermissionRead)
	member := w.addProject(t, "general", nil)
	w.joinProject(t, user, member)
	ctx := userCtx(user)
	download := func() error {
		_, err := s.FileTarget(ctx, v.ID, grantOf(t, "download"))
		return err
	}

	policy := w.policyOf(t, "download-file")
	w.exec(t, `INSERT INTO user_storage_group_assignments (user_id, storage_group_id, storage_policy_id) VALUES ($1, $2, $3)`, user.UUID(), otherGroup, policy)
	if err := download(); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a user assignment on another storage group: %v, want forbidden", err)
	}
	w.exec(t, `UPDATE user_storage_group_assignments SET storage_group_id = $2 WHERE user_id = $1`, user.UUID(), group)
	if err := download(); err != nil {
		t.Errorf("a user assignment on the storage group of the volume: %v", err)
	}
	w.exec(t, `DELETE FROM user_storage_group_assignments WHERE user_id = $1`, user.UUID())

	w.exec(t, `INSERT INTO project_storage_group_assignments (project_id, storage_group_id, storage_policy_id) VALUES ($1, $2, $3)`, member.UUID(), group, policy)
	if err := download(); err != nil {
		t.Errorf("an assignment of a project the user is a member of: %v", err)
	}
	w.exec(t, `DELETE FROM project_storage_group_assignments WHERE project_id = $1`, member.UUID())
	if err := download(); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("no assignment left: %v, want forbidden", err)
	}

	w.exec(t, `INSERT INTO domain_storage_group_assignments (domain_id, storage_group_id, storage_policy_id) VALUES ($1, $2, $3)`, w.domain, group, policy)
	if err := download(); err != nil {
		t.Errorf("an assignment of the domain: %v", err)
	}
}

func TestFileTargetIgnoresAProjectOfAnotherDomain(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, _ := w.readyFileVFolder(t, s)
	user := w.addUser(t)
	w.grantIn(t, user, w.project.Runtime(), rbac.PermissionRead)
	other := newWorld(t, pool)
	foreign := other.addProject(t, "general", nil)
	w.allowFilesInProject(t, foreign, "download-file")
	w.joinProject(t, user, foreign)
	if _, err := s.FileTarget(userCtx(user), v.ID, grantOf(t, "download")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a project of another domain: %v, want forbidden", err)
	}
}
