package workerrevisionports_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	workerrevisionports "github.com/lablup/backend.ai/internal/store/worker/revisionports"
)

const definition = `{"models": [{"name": "m", "service": {"port": 8000, "health_check": {"enable": true, "path": "/ready"}}}]}`

func TestFillWritesTheRevisionsWithNoPortOnce(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Release)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	scan := func(sql string, args ...any) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := conn.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	exec(`SET session_replication_role = replica`)
	variant := scan(`INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv-fill', $1) RETURNING id`, definition)
	dep := uuid.Must(uuid.NewV7())
	exec(`INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, open_to_public, state, desired_state, state_changed_at, updated_at, replica_count)
		VALUES ($1, 'fill', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), false, 'ready', 'ready', now(), now(), 1)`, dep)
	// revision makes a deployment revision and its model revision; a resolved definition is the
	// complete one, any other an override.
	revision := func(number int, definition string, resolved bool) uuid.UUID {
		id := scan(`INSERT INTO deployment_revisions (deployment_id, revision_number, termination_grace_period)
			VALUES ($1, $2, 0) RETURNING id`, dep, number)
		exec(`INSERT INTO model_revisions (model_deployment_id, revision_number, deployment_revision_id, runtime_variant_id,
			model_definition_override, model_definition_resolved) VALUES ($1, $2, $3, $4, NULLIF($5, '')::jsonb, $6)`,
			dep, number, id, variant, definition, resolved)
		return id
	}
	plain := revision(1, "", false)
	overridden := revision(2, `{"models": [{"service": {"port": 9000}}]}`, false)
	filled := revision(3, "", false)
	moved := revision(4, `{"models": [{"service": {"port": 9100, "health_check": {"enable": true, "path": "/ready"}}}]}`, true)
	// A deployment revision with no model revision names no model.
	scan(`INSERT INTO deployment_revisions (deployment_id, revision_number, termination_grace_period) VALUES ($1, 5, 0) RETURNING id`, dep)
	volume := scan(`INSERT INTO storage_volumes (name, storage_group_id) VALUES ('vol-fill', gen_random_uuid()) RETURNING id`)
	folder := scan(`INSERT INTO vfolders (name, project_id, storage_volume_id, quota_scope_id, usage_mode, default_mount_permission, cloneable, state, relative_path)
		VALUES ('m', gen_random_uuid(), $1, 'project:x', 'model', 'ro', false, 'ready', 'a/b') RETURNING id`, volume)
	exec(`UPDATE model_revisions SET model_vfolder_id = $1, model_definition_path = 'm.toml' WHERE deployment_revision_id = $2`, folder, plain)
	exec(`INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol) VALUES ($1, 0, 7000, 'http')`, filled)

	store, err := workerrevisionports.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	pass := func() (wrote int) {
		t.Helper()
		revisions, err := store.Portless(ctx, deployment.RevisionID{}, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range revisions {
			layers, ok := r.Layers()
			if !ok {
				continue
			}
			serving, err := deployment.ServingOf(layers...)
			if err != nil {
				t.Fatal(err)
			}
			done, err := store.Fill(ctx, r.ID, serving)
			if err != nil {
				t.Fatal(err)
			}
			if done {
				wrote++
			}
		}
		return wrote
	}
	// The ids in pages of one, as the job reads them.
	var after deployment.RevisionID
	var listed []uuid.UUID
	for {
		page, err := store.Portless(ctx, after, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		after = page[0].ID
		listed = append(listed, after.UUID())
	}
	if !slices.Equal(listed, []uuid.UUID{plain, overridden, moved}) {
		t.Fatalf("portless = %v, want %s, %s and %s", listed, plain, overridden, moved)
	}
	all, err := store.Portless(ctx, deployment.RevisionID{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if f := all[0].Folder; f.VolumeName != "vol-fill" || f.QuotaScopeID != "project:x" || f.VFolderID.UUID() != folder || f.RelativePath != "a/b" || f.DefinitionPath != "m.toml" {
		t.Errorf("folder = %+v", f)
	}
	if f := all[1].Folder; f.VolumeName != "" {
		t.Errorf("folder of a revision with no model = %+v", f)
	}
	changed := func() bool {
		t.Helper()
		var ok bool
		if err := conn.QueryRow(ctx, `SELECT route_changed_at IS NOT NULL FROM deployments WHERE id = $1`, dep).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if changed() {
		t.Fatal("the route changed before a fill")
	}
	if n := pass(); n != 3 {
		t.Fatalf("first pass wrote %d, want 3", n)
	}
	if !changed() {
		t.Error("a fill does not mark the route")
	}
	if n := pass(); n != 0 {
		t.Errorf("second pass wrote %d, want 0", n)
	}
	for id, port := range map[uuid.UUID]int{plain: 8000, overridden: 9000, filled: 7000, moved: 9100} {
		var got, checks int
		if err := conn.QueryRow(ctx, `SELECT p.port, count(r.health_check_port) FROM deployment_revisions r
			JOIN deployment_revision_ports p ON p.deployment_revision_id = r.id WHERE r.id = $1 GROUP BY p.port`, id).Scan(&got, &checks); err != nil {
			t.Fatal(err)
		}
		if got != port || (checks == 1) != (id != filled) {
			t.Errorf("revision %s: port %d, health checks %d", id, got, checks)
		}
	}
}
