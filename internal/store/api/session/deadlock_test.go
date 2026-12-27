package sessionstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// A create that runs again after a deadlock records the user directory it makes once.
func TestCreateThatRunsAgainRecordsTheUserDirectoryOnce(t *testing.T) {
	e := newEnv(t)
	e.provision(t)
	var vfolder uuid.UUID
	e.Scan(t, &vfolder, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('.local', @p1, '/mnt/vf', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, pgx.NamedArgs{"p1": e.Project})
	// The first commit ends in a deadlock, after the whole body ran.
	e.Exec(t, `CREATE SEQUENCE commits`)
	e.Exec(t, `CREATE FUNCTION deadlock_once() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		IF nextval('commits') = 1 THEN RAISE EXCEPTION USING ERRCODE = '40P01'; END IF; RETURN NEW; END $$`)
	e.Exec(t, `CREATE CONSTRAINT TRIGGER deadlock_once AFTER INSERT ON sessions DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW EXECUTE FUNCTION deadlock_once()`)

	image, name := entity.NewID[entity.ImageKind](e.Image), "again"
	_, err := e.store.Create(e.admin, session.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name,
		ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
		KernelGroup: session.KernelGroupInput{
			ImageID: &image, Resources: []session.SlotInput{slot("cpu", "1")},
			Mounts: []session.MountInput{{VFolderID: entity.NewID[entity.VFolderKind](vfolder)}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var records int
	if err := e.Pool.QueryRow(t.Context(), `SELECT count(*) FROM transition_history WHERE target_type = 'user_directory'`).Scan(&records); err != nil || records != 1 {
		t.Fatalf("history rows of the user directory = %d, %v, want 1", records, err)
	}
}
