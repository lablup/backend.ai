package app_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	workerrevisionports "github.com/lablup/backend.ai/internal/store/worker/revisionports"
	revisionportsjob "github.com/lablup/backend.ai/internal/worker/revisionports"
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

// A revision main made: its command and its preset values are not on the deployment revision
// until the worker fills it, and no replica is made before that.
func TestAMigratedModelRevisionIsServedAsANewOneIs(t *testing.T) {
	t.Parallel()
	var asked []deployment.ReplicaSession
	h := newHarnessWith(t, requestedSessions{asked: &asked})
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	variant := h.scan(`INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv-'||gen_random_uuid()::text, '{}') RETURNING id`)
	folder := h.scan(`INSERT INTO vfolders (name, project_id, storage_volume_id, quota_scope_id, usage_mode, default_mount_permission, cloneable, state)
		VALUES ('m', $1, gen_random_uuid(), 'project:x', 'model', 'ro', false, 'ready') RETURNING id`, h.proj)
	extra := h.scan(`SELECT gen_random_uuid()`)
	h.exec(`UPDATE deployment_revisions SET startup_command = 'not run',
		environ = '{"KEEP":"1","OVERRIDDEN":"revision","BACKEND_MODEL_PATH":"/elsewhere","이름":"not set"}' WHERE id = $1`, d.current)
	model := h.modelRevision(d.current, variant, `{"models":[{"name":"m","model_path":"/models/my_model","service":{"port":8000,"start_command":"serve {model_path}",
		"health_check":{"enable":true,"path":"/health","max_retries":0}}}]}`)
	h.exec(`UPDATE model_revisions SET model_vfolder_id = $2 WHERE id = $1`, model, folder)
	// 0112 put the model folder in the mounts, ahead of the others.
	mount := func(vfolder uuid.UUID, destination, permission string) {
		h.exec(`INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
			VALUES ($1, $2, $3, $4)`, d.current, vfolder, destination, permission)
	}
	mount(folder, "/models", "ro")
	mount(extra, "/data", "rw")
	preset := func(target, key, value string) {
		id := h.scan(`INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
			VALUES ($1, $2, 1, $3, 'str', $4) RETURNING id`, variant, key, target, key)
		h.exec(`INSERT INTO model_revision_preset_values (model_revision_id, runtime_variant_preset_id, preset_target, value_type, key, value)
			VALUES ($1, $2, $3, 'str', $4, $5)`, model, id, target, key, value)
	}
	preset("env", "OVERRIDDEN", "preset")
	preset("args", "--threads", "4")

	for range 5 {
		h.round(false)
	}
	if len(asked) != 0 {
		t.Errorf("%d replica sessions were asked for before the revision was filled: command %v, environ %s",
			len(asked), asked[0].StartupCommand, asked[0].Environ)
	}
	asked = nil
	h.exec(`UPDATE replicas SET state = 'terminated' WHERE deployment_id = $1`, d.id)

	h.fillRevisions()
	h.settle(false, func() bool { return len(asked) > 0 })

	got := asked[0]
	if got.StartupCommand == nil || *got.StartupCommand != "cd /models/my_model && {\nserve /models/my_model --threads 4\n}" {
		t.Errorf("startup command = %v", got.StartupCommand)
	}
	var environ map[string]string
	if err := json.Unmarshal(got.Environ, &environ); err != nil {
		t.Fatal(err)
	}
	name := h.text(`SELECT name FROM deployments WHERE id = $1`, d.id)
	want := map[string]string{"KEEP": "1", "OVERRIDDEN": "preset", "BACKEND_MODEL_NAME": name, "BACKEND_MODEL_PATH": "/models/my_model"}
	if !maps.Equal(environ, want) {
		t.Errorf("environ = %v, want %v", environ, want)
	}
	var mounts []string
	for _, m := range got.Mounts {
		if m.VFolderID != nil && m.Destination != nil {
			mounts = append(mounts, m.VFolderID.UUID().String()+" "+*m.Destination)
		}
	}
	if wantMounts := []string{folder.String() + " /models", extra.String() + " /data"}; !slices.Equal(mounts, wantMounts) {
		t.Errorf("mounts = %v, want %v", mounts, wantMounts)
	}
	if n := h.count(`SELECT count(*) FROM deployment_revisions WHERE id = $1 AND environ::jsonb ? '이름'`, d.current); n != 1 {
		t.Errorf("revisions that keep the name no kernel takes = %d, want 1", n)
	}
	if n := h.count(`SELECT health_check_max_retries FROM deployment_revisions WHERE id = $1`, d.current); n != 1 {
		t.Errorf("max retries = %d, want 1", n)
	}
}

// main did not run the stored startup command of a model deployment whose definition names none.
func TestAMigratedModelRevisionWithNoCommandRunsTheOneOfTheImage(t *testing.T) {
	t.Parallel()
	for name, definition := range map[string]string{
		"no command": `{"models":[{"name":"m","model_path":"/models","service":{"port":8000}}]}`,
		"rejected":   `{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve ${{ x }}"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
			h.migrated(definition, d.current)
			h.exec(`UPDATE deployment_revisions SET startup_command = 'not run' WHERE id = $1`, d.current)
			h.fillRevisions()
			if n := h.count(`SELECT count(*) FROM deployment_revisions r JOIN deployment_revision_ports p ON p.deployment_revision_id = r.id
				WHERE r.id = $1 AND r.startup_command IS NULL`, d.current); n != 1 {
				t.Errorf("filled revisions with no startup command = %d, want 1", n)
			}
		})
	}
}

// A rollback to a revision that is not filled yet stops no replica until there is one to
// replace it.
func TestARollbackToAnUnfilledRevisionKeepsTheReplicas(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	const settings = `{"max_surge":{"count":0},"max_unavailable":{"count":1}}`
	d := h.newDeployed(deployment.StrategyRolling, settings, 3)
	next := h.activate(d.id, 2, deployment.StrategyRolling, settings)
	h.migrated(`{"models":[{"service":{"port":8000}}]}`, next)
	running := func(revision uuid.UUID) int {
		return h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state = 'running'`, revision)
	}
	for range 10 {
		h.round(true)
	}
	if n := running(d.current); n != 3 {
		t.Fatalf("replicas of the current revision while the target is unfilled = %d, want 3", n)
	}
	h.fillRevisions()
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if old, filled := running(d.current), running(next); old != 0 || filled != 3 {
		t.Fatalf("replicas after the fill = %d old and %d new, want 0 and 3", old, filled)
	}
}

// migrated makes the revision one main made with the definition.
func (h *harness) migrated(definition string, revision uuid.UUID) {
	variant := h.scan(`INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv-'||gen_random_uuid()::text, '{}') RETURNING id`)
	h.modelRevision(revision, variant, definition)
}

// modelRevision gives the deployment revision its model revision, with the definition complete as
// main stored it, none for "".
func (h *harness) modelRevision(revision, variant uuid.UUID, definition string) uuid.UUID {
	h.exec(`INSERT INTO model_deployments (id) SELECT deployment_id FROM deployment_revisions WHERE id = $1 ON CONFLICT DO NOTHING`, revision)
	return h.scan(`INSERT INTO model_revisions (model_deployment_id, revision_number, deployment_revision_id, runtime_variant_id,
			model_definition_override, model_definition_resolved)
		SELECT deployment_id, revision_number, id, $2, NULLIF($3, '')::jsonb, $3 <> '' FROM deployment_revisions WHERE id = $1
		RETURNING id`, revision, variant, definition)
}

func (h *harness) fillRevisions() {
	h.t.Helper()
	store, err := workerrevisionports.New(h.pool)
	if err != nil {
		h.t.Fatal(err)
	}
	job, err := revisionportsjob.New(store, nil, revisionportsjob.Options{}, stillClock{})
	if err != nil {
		h.t.Fatal(err)
	}
	if err := job.Once(h.ctx); err != nil {
		h.t.Fatal(err)
	}
}
