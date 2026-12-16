package vfolderstore_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func TestFileTargetGatesTheReadAndTheWriteOfTheVFolder(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	owner, reader := w.addUser(t), w.addUser(t)
	ownerID := owner.UUID()
	personal := w.addProject(t, "personal", &ownerID)
	w.grantIn(t, owner, personal.Runtime(), rbac.PermissionRead|rbac.PermissionUpdate)
	w.grantIn(t, reader, personal.Runtime(), rbac.PermissionRead)

	v, err := s.Create(w.admin, vfolder.CreateInput{Name: "files-" + suffix(), ProjectID: &personal, StorageVolumeID: volumeID(vol)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.FileTarget(w.admin, v.ID, vfolder.IssueFileTokenReadOperation()); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a vfolder that is creating: %v, want a conflict", err)
	}
	w.exec(t, `UPDATE vfolders SET state = 'ready' WHERE id = $1`, v.ID.UUID())

	got, err := s.FileTarget(userCtx(reader), v.ID, vfolder.IssueFileTokenReadOperation())
	if err != nil {
		t.Fatalf("the reader reads: %v", err)
	}
	if got.VFolderID != v.ID || got.VolumeName == "" || got.QuotaScopeID != v.QuotaScopeID {
		t.Errorf("target = %+v", got)
	}
	if _, err := s.FileTarget(userCtx(reader), v.ID, vfolder.IssueFileTokenWriteOperation()); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("the reader writes: %v, want forbidden", err)
	}
	if _, err := s.FileTarget(userCtx(owner), v.ID, vfolder.IssueFileTokenWriteOperation()); err != nil {
		t.Errorf("the owner writes: %v", err)
	}
	w.exec(t, `UPDATE vfolders SET desired_state = 'purged' WHERE id = $1`, v.ID.UUID())
	if _, err := s.FileTarget(w.admin, v.ID, vfolder.IssueFileTokenReadOperation()); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a vfolder under a purge request: %v, want a conflict", err)
	}
}
