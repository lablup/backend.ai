package app_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	workerrevisionports "github.com/lablup/backend.ai/internal/store/worker/revisionports"
	revisionportsjob "github.com/lablup/backend.ai/internal/worker/revisionports"
	"github.com/lablup/backend.ai/migrations"
)

// requestedSessions keeps what each replica session asks for.
type requestedSessions struct {
	fakeSessions
	asked *[]deployment.ReplicaSession
}

func (s requestedSessions) Create(ctx context.Context, tx pgx.Tx, in deployment.ReplicaSession) (deployment.SessionResult, error) {
	*s.asked = append(*s.asked, in)
	return s.fakeSessions.Create(ctx, tx, in)
}

type stillClock struct{}

func (stillClock) Now() time.Time                       { return time.Unix(0, 0) }
func (stillClock) After(time.Duration) <-chan time.Time { return nil }

// migrate runs the data statements of the migration of name on the rows of the test.
func (h *harness) migrate(name string) {
	h.t.Helper()
	files, err := fs.Glob(migrations.Files, "*_"+name+".sql")
	if err != nil || len(files) != 1 {
		h.t.Fatalf("migration %s: %v %v", name, files, err)
	}
	file, err := fs.ReadFile(migrations.Files, files[0])
	if err != nil {
		h.t.Fatal(err)
	}
	_, block, _ := strings.Cut(string(file), "-- +goose StatementBegin")
	block, _, _ = strings.Cut(block, "-- +goose StatementEnd")
	h.exec(block)
}

// A revision main made: its command and its preset values are not on the deployment revision
// until the worker fills it, and no replica is made before that.
func TestAMigratedModelRevisionIsServedAsANewOneIs(t *testing.T) {
	var asked []deployment.ReplicaSession
	h := newHarnessWith(t, requestedSessions{asked: &asked})
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	variant := h.scan(`INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv-'||gen_random_uuid()::text, '{}') RETURNING id`)
	folder := h.scan(`INSERT INTO vfolders (name, project_id, storage_volume_id, quota_scope_id, usage_mode, default_mount_permission, cloneable, state)
		VALUES ('m', $1, gen_random_uuid(), 'project:x', 'model', 'ro', false, 'ready') RETURNING id`, h.proj)
	extra := h.scan(`SELECT gen_random_uuid()`)
	h.exec(`UPDATE deployment_revisions SET runtime_variant_id = $2, model_vfolder_id = $3, environ = '{"KEEP":"1","OVERRIDDEN":"revision"}',
		model_definition = '{"models":[{"name":"m","model_path":"/srv/model","service":{"port":8000,"start_command":"serve {model_path}"}}]}'
		WHERE id = $1`, d.current, variant, folder)
	h.exec(`INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
		VALUES ($1, $2, '/data', 'rw')`, d.current, extra)
	preset := func(target, key, value string) {
		id := h.scan(`INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
			VALUES ($1, $2, 1, $3, 'str', $4) RETURNING id`, variant, key, target, key)
		h.exec(`INSERT INTO deployment_revision_runtime_variant_preset_values (deployment_revision_id, runtime_variant_preset_id, preset_target, value_type, key, value)
			VALUES ($1, $2, $3, 'str', $4, $5)`, d.current, id, target, key, value)
	}
	preset("env", "OVERRIDDEN", "preset")
	preset("args", "--threads", "4")
	h.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('deployment', $1)`, d.id)
	h.migrate("migrate_model_values")
	h.migrate("model_folder_mounts")

	for range 5 {
		h.round(false)
	}
	if len(asked) != 0 {
		t.Errorf("%d replica sessions were asked for before the revision was filled: command %v, environ %s",
			len(asked), asked[0].StartupCommand, asked[0].Environ)
	}
	asked = nil
	h.exec(`UPDATE replicas SET state = 'terminated' WHERE deployment_id = $1`, d.id)

	store, err := workerrevisionports.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}
	job, err := revisionportsjob.New(store, nil, revisionportsjob.Options{}, stillClock{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.settle(false, func() bool { return len(asked) > 0 })

	got := asked[0]
	if got.StartupCommand == nil || *got.StartupCommand != "cd /srv/model && {\nserve /srv/model --threads 4\n}" {
		t.Errorf("startup command = %v", got.StartupCommand)
	}
	var environ map[string]string
	if err := json.Unmarshal(got.Environ, &environ); err != nil {
		t.Fatal(err)
	}
	name := h.text(`SELECT name FROM deployments WHERE id = $1`, d.id)
	want := map[string]string{"KEEP": "1", "OVERRIDDEN": "preset", "BACKEND_MODEL_NAME": name, "BACKEND_MODEL_PATH": "/srv/model"}
	if !maps.Equal(environ, want) {
		t.Errorf("environ = %v, want %v", environ, want)
	}
	var mounts []string
	for _, m := range got.Mounts {
		if m.VFolderID != nil && m.Destination != nil {
			mounts = append(mounts, m.VFolderID.UUID().String()+" "+*m.Destination)
		}
	}
	if wantMounts := []string{folder.String() + " /srv/model", extra.String() + " /data"}; !slices.Equal(mounts, wantMounts) {
		t.Errorf("mounts = %v, want %v", mounts, wantMounts)
	}
}
