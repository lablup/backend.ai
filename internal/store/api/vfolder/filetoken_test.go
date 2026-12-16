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
func (w world) allowFiles(t *testing.T, user entity.UserID, perms string) {
	t.Helper()
	w.exec(t, `UPDATE storage_policies SET permissions = '`+perms+`' WHERE id = (SELECT storage_policy_id FROM users WHERE id = $1)`, user.UUID())
}

func TestFileTargetGatesTheReadAndTheWriteOfTheVFolder(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	v, _ := w.readyFileVFolder(t, s)
	reader, writer, writeOnly := w.addUser(t), w.addUser(t), w.addUser(t)
	for _, u := range []entity.UserID{reader, writer, writeOnly} {
		w.allowFiles(t, u, "{upload-file,download-file,modify-vfolder}")
	}
	w.grantIn(t, reader, w.project.Runtime(), rbac.PermissionRead)
	w.grantIn(t, writer, w.project.Runtime(), rbac.PermissionRead|rbac.PermissionUpdate)
	w.grantIn(t, writeOnly, w.project.Runtime(), rbac.PermissionUpdate)

	got, err := s.FileTarget(userCtx(reader), v.ID, grantOf(t, "download", "list"))
	if err != nil {
		t.Fatalf("the reader reads: %v", err)
	}
	if got.VFolderID != v.ID || got.VolumeName == "" || got.QuotaScopeID != v.QuotaScopeID {
		t.Errorf("target = %+v", got)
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
	w.allowFiles(t, user, "{download-file}")
	if _, err := s.FileTarget(ctx, v.ID, grantOf(t, "download")); err != nil {
		t.Errorf("download with download-file: %v", err)
	}
	if _, err := s.FileTarget(ctx, v.ID, grantOf(t, "download", "upload")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("upload without upload-file: %v, want forbidden", err)
	}
	w.allowFiles(t, user, "{modify-vfolder}")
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
	w.allowFiles(t, user, "{download-file}")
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
	w.exec(t, `UPDATE vfolders SET state = 'deleted' WHERE id = $1`, v.ID.UUID())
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
	w.exec(t, `UPDATE storage_volumes SET state = 'deleted' WHERE id = $1`, vol)
	if _, err := s.FileTarget(w.admin, v.ID, grantOf(t, "list")); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a vfolder on a deleted volume: %v, want a conflict", err)
	}
}
