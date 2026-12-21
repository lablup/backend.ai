package workerartifactregistryscan_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerartifactregistryscan "github.com/lablup/backend.ai/internal/store/worker/artifactregistryscan"
)

func wakeFor(t *testing.T, pool *pgxpool.Pool) *wakeup.Notifier {
	t.Helper()
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return wake
}

func TestAScanBeginsThenFinishesWithTheArtifactsItFound(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workerartifactregistryscan.New(pool, wakeFor(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	var registry, scan uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO artifact_registries (name, type, url) VALUES ('r', 'huggingface', 'https://hf.co') RETURNING id`).Scan(&registry); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO artifact_registry_scans (artifact_registry_id, options, desired_state, state)
		VALUES ($1, '{}', 'succeeded', 'pending') RETURNING id`, registry).Scan(&scan); err != nil {
		t.Fatal(err)
	}

	cands, err := store.BeginCandidates(ctx, time.Hour, time.Hour, 10)
	if err != nil || !slices.Equal(cands, []uuid.UUID{scan}) {
		t.Fatalf("BeginCandidates = %v, %v, want the scan", cands, err)
	}
	if moved, err := store.Begin(ctx, cands); err != nil || !slices.Equal(moved, cands) {
		t.Fatalf("Begin = %v, %v", moved, err)
	}
	report, err := json.Marshal(artifactregistry.ScanReport{Artifacts: []artifactregistry.ScannedArtifact{{
		Type: "model", Name: "found", Revisions: []artifactregistry.ScannedRevision{{Version: "main"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Report(ctx, scan, artifactregistry.ObservedScanSucceeded, report); err != nil {
		t.Fatal(err)
	}
	cands, err = store.FinishCandidates(ctx, time.Hour, time.Hour, 10)
	if err != nil || !slices.Equal(cands, []uuid.UUID{scan}) {
		t.Fatalf("FinishCandidates = %v, %v, want the scan", cands, err)
	}
	if moved, err := store.Finish(ctx, cands); err != nil || !slices.Equal(moved, cands) {
		t.Fatalf("Finish = %v, %v", moved, err)
	}
	var revisions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM artifact_revisions r JOIN artifacts a ON a.id = r.artifact_id
		WHERE a.name = 'found' AND r.state = 'scanned'`).Scan(&revisions); err != nil || revisions != 1 {
		t.Fatalf("revisions = %d, %v, want 1 scanned", revisions, err)
	}
}

func TestAReportThatCannotBeAppliedSettlesOnlyItsScanAsFailed(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workerartifactregistryscan.New(pool, wakeFor(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	scanOf := func(name string) uuid.UUID {
		t.Helper()
		var registry, scan uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO artifact_registries (name, type, url) VALUES ($1, 'huggingface', 'https://hf.co') RETURNING id`, name).Scan(&registry); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO artifact_registry_scans (artifact_registry_id, options, desired_state, state)
			VALUES ($1, '{}', 'succeeded', 'pending') RETURNING id`, registry).Scan(&scan); err != nil {
			t.Fatal(err)
		}
		return scan
	}
	bad, good := scanOf("bad"), scanOf("good")
	if _, err := store.Begin(ctx, []uuid.UUID{bad, good}); err != nil {
		t.Fatal(err)
	}
	if err := store.Report(ctx, bad, artifactregistry.ObservedScanSucceeded, []byte(`"not a report"`)); err != nil {
		t.Fatal(err)
	}
	ok, err := json.Marshal(artifactregistry.ScanReport{})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Report(ctx, good, artifactregistry.ObservedScanSucceeded, ok); err != nil {
		t.Fatal(err)
	}
	done, err := store.Finish(ctx, []uuid.UUID{bad, good})
	if err != nil || len(done) != 2 {
		t.Fatalf("Finish = %v, %v, want both scans settled", done, err)
	}
	states := map[uuid.UUID]string{}
	for _, id := range []uuid.UUID{bad, good} {
		var s string
		if err := pool.QueryRow(ctx, `SELECT state FROM artifact_registry_scans WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		states[id] = s
	}
	if states[bad] != "failed" || states[good] != "succeeded" {
		t.Fatalf("states = %v, want bad failed and good succeeded", states)
	}
	var result, phase string
	if err := pool.QueryRow(ctx, `SELECT result, phase FROM transition_history WHERE target_id = $1 AND to_state = 'failed'`, bad).Scan(&result, &phase); err != nil {
		t.Fatal(err)
	}
	if result != "failure" || phase != artifactregistry.PhaseFailScan {
		t.Fatalf("history row = %q, %q, want a failure of fail_scan", result, phase)
	}
}

// modelImport is a running scan of one model that carries the import, with the report it
// observed. credential is the credential the scan names.
type modelImport struct {
	pool       *pgxpool.Pool
	store      *workerartifactregistryscan.Store
	ctx        context.Context
	registry   uuid.UUID
	scan       uuid.UUID
	credential uuid.UUID
	vfolder    uuid.UUID
}

// importOptions set what the scan names and what the database has.
type importOptions struct {
	models string
	// noStorage leaves the database with no default artifact storage.
	noStorage bool
	// vfolder makes the scan name a vfolder that exists, gone makes it name one that was deleted.
	vfolder, gone bool
	// artifact and revision are the state of the revision and artifact the report finds, when
	// they are there already.
	revisionState, revisionDesired, artifactState string
}

func newModelImport(t *testing.T, o importOptions, report artifactregistry.ScanReport) modelImport {
	t.Helper()
	pool := dbtest.New(t)
	store, err := workerartifactregistryscan.New(pool, wakeFor(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	m := modelImport{pool: pool, store: store, ctx: requestctx.WithActor(t.Context(), requestctx.WorkerActor())}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(m.ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := pool.QueryRow(m.ctx, `INSERT INTO artifact_registries (name, type, url) VALUES ('r', 'huggingface', 'https://hf.co') RETURNING id`).Scan(&m.registry); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(m.ctx, `INSERT INTO credentials (name, type, secret) VALUES ('mine', 'token', 'x') RETURNING id`).Scan(&m.credential); err != nil {
		t.Fatal(err)
	}
	if !o.noStorage {
		exec(`WITH s AS (
			INSERT INTO artifact_storages (name, type, storage_proxy_name, is_default) VALUES ('storage', 'vfs_storage', 'proxy', true) RETURNING id)
			INSERT INTO storage_namespaces (artifact_storage_id, namespace) SELECT id, 'ns' FROM s`)
	}
	var folder *uuid.UUID
	if o.vfolder || o.gone {
		var domain, project uuid.UUID
		if err := pool.QueryRow(m.ctx, `INSERT INTO domains (name, state) VALUES ('d', 'ready') RETURNING id`).Scan(&domain); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('p', 0, 0, 0) ON CONFLICT DO NOTHING`)
		if err := pool.QueryRow(m.ctx, `INSERT INTO projects (name, domain_id, type, resource_policy, total_resource_slots, allowed_vfolder_hosts)
			VALUES ('p', $1, 'general', 'p', '{}', '{}') RETURNING id`, domain).Scan(&project); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(m.ctx, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
			VALUES ('mine', $1, '/mnt/mine', 'user:x', 'model', false, 'rw', 'ready') RETURNING id`, project).Scan(&m.vfolder); err != nil {
			t.Fatal(err)
		}
		folder = &m.vfolder
	}
	if err := pool.QueryRow(m.ctx, `INSERT INTO artifact_registry_scans (artifact_registry_id, options, credential_id, import_requested, target_vfolder_requested, target_vfolder_id, desired_state, state)
		VALUES ($1, $2::jsonb, $3, true, $4, $5, 'succeeded', 'pending') RETURNING id`, m.registry, o.models, m.credential, folder != nil, folder).Scan(&m.scan); err != nil {
		t.Fatal(err)
	}
	if o.revisionState != "" || o.artifactState != "" {
		state := o.artifactState
		if state == "" {
			state = "ready"
		}
		var artifact uuid.UUID
		if err := pool.QueryRow(m.ctx, `INSERT INTO artifacts (type, name, registry_id, readonly, state, deleted_at) VALUES ('model', 'org/model', $1, true, $2::text, CASE WHEN $2::text = 'ready' THEN NULL ELSE now() END) RETURNING id`, m.registry, state).Scan(&artifact); err != nil {
			t.Fatal(err)
		}
		rs := o.revisionState
		if rs == "" {
			rs = "scanned"
		}
		var desired *string
		if o.revisionDesired != "" {
			desired = &o.revisionDesired
		}
		exec(`INSERT INTO artifact_revisions (artifact_id, version, state, desired_state, import_id) VALUES ($1, 'main', $2, $3::text, CASE WHEN $3::text = 'available' THEN gen_random_uuid() END)`, artifact, rs, desired)
	}
	if o.gone {
		exec(`DELETE FROM vfolders WHERE id = $1`, m.vfolder)
	}
	if _, err := store.Begin(m.ctx, []uuid.UUID{m.scan}); err != nil {
		t.Fatal(err)
	}
	observed, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Report(m.ctx, m.scan, artifactregistry.ObservedScanSucceeded, observed); err != nil {
		t.Fatal(err)
	}
	return m
}

func oneModel(version string) artifactregistry.ScanReport {
	return artifactregistry.ScanReport{Artifacts: []artifactregistry.ScannedArtifact{{
		Type: "model", Name: "org/model", Revisions: []artifactregistry.ScannedRevision{{Version: version}},
	}}}
}

const modelOnly = `{"models":[{"model_id":"org/model"}]}`

type revisionRow struct {
	id         uuid.UUID
	state      string
	desired    *string
	credential *uuid.UUID
	namespace  *uuid.UUID
	vfolder    *uuid.UUID
	prefix     *string
}

func (m modelImport) revision(t *testing.T) revisionRow {
	t.Helper()
	var r revisionRow
	if err := m.pool.QueryRow(m.ctx, `SELECT r.id, r.state, r.desired_state, r.import_credential_id, r.storage_namespace_id, r.target_vfolder_id, r.storage_prefix
		FROM artifact_revisions r JOIN artifacts a ON a.id = r.artifact_id WHERE a.name = 'org/model'`).Scan(&r.id, &r.state, &r.desired, &r.credential, &r.namespace, &r.vfolder, &r.prefix); err != nil {
		t.Fatal(err)
	}
	return r
}

type scanRow struct {
	state      string
	credential *uuid.UUID
	revision   *uuid.UUID
}

func (m modelImport) scanRow(t *testing.T) scanRow {
	t.Helper()
	var r scanRow
	if err := m.pool.QueryRow(m.ctx, `SELECT state, credential_id, artifact_revision_id FROM artifact_registry_scans WHERE id = $1`, m.scan).Scan(&r.state, &r.credential, &r.revision); err != nil {
		t.Fatal(err)
	}
	return r
}

func (m modelImport) finish(t *testing.T) {
	t.Helper()
	if done, err := m.store.Finish(m.ctx, []uuid.UUID{m.scan}); err != nil || len(done) != 1 {
		t.Fatalf("Finish = %v, %v", done, err)
	}
}

// wantFailedAndUntouched checks that the scan failed, let go of the credential and settled on no
// revision, and that the revision has no request.
func (m modelImport) wantFailedAndUntouched(t *testing.T, state string) {
	t.Helper()
	got := m.scanRow(t)
	if got.state != "failed" || got.credential != nil || got.revision != nil {
		t.Fatalf("scan = %+v, want failed with no credential and no revision", got)
	}
	var requested int
	if err := m.pool.QueryRow(m.ctx, `SELECT count(*) FROM artifact_revisions WHERE import_id IS NOT NULL OR import_credential_id IS NOT NULL`).Scan(&requested); err != nil || requested != 0 {
		t.Fatalf("revisions with an import = %d, %v, want none", requested, err)
	}
	if state != "" {
		if r := m.revision(t); r.state != state {
			t.Fatalf("revision state = %s, want %s", r.state, state)
		}
	}
}

// A scan that imports a model requests the import of the revision it found with the credential
// it named and the default storage, and settles on the revision and lets go of the credential.
func TestAScanOfAModelRequestsItsImportWithTheCredentialOfTheScan(t *testing.T) {
	m := newModelImport(t, importOptions{models: modelOnly}, oneModel("main"))
	m.finish(t)
	r := m.revision(t)
	if r.state != "scanned" || r.desired == nil || *r.desired != "available" || r.credential == nil || *r.credential != m.credential || r.namespace == nil || r.vfolder != nil {
		t.Fatalf("revision = %+v, want scanned with the import available, the credential and the default namespace", r)
	}
	if got := m.scanRow(t); got.state != "succeeded" || got.credential != nil || got.revision == nil || *got.revision != r.id {
		t.Fatalf("scan = %+v, want succeeded with no credential and the revision", got)
	}
}

// A vfolder the scan names is where the import goes, and the prefix of an earlier import does not stay.
func TestAScanOfAModelImportsIntoTheVFolderItNamesWithNoOldPrefix(t *testing.T) {
	m := newModelImport(t, importOptions{models: modelOnly, vfolder: true, revisionState: "failed"}, oneModel("main"))
	if _, err := m.pool.Exec(m.ctx, `UPDATE artifact_revisions SET storage_prefix = 'old/prefix'`); err != nil {
		t.Fatal(err)
	}
	m.finish(t)
	r := m.revision(t)
	if r.state != "scanned" || r.vfolder == nil || *r.vfolder != m.vfolder || r.namespace != nil || r.prefix != nil {
		t.Fatalf("revision = %+v, want scanned into the vfolder, no namespace and no old prefix", r)
	}
}

// A revision that cannot take an import now is left as it is and the scan still settles on it.
func TestAScanOfAModelLeavesARevisionThatCannotTakeTheImportAlone(t *testing.T) {
	for _, c := range []struct{ name, state, desired string }{
		{"available", "available", ""},
		{"pulling", "pulling", "available"},
		{"has a request", "scanned", "available"},
		{"needs approval", "needs_approval", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newModelImport(t, importOptions{models: modelOnly, revisionState: c.state, revisionDesired: c.desired}, oneModel("main"))
			m.finish(t)
			r := m.revision(t)
			if r.state != c.state || r.credential != nil {
				t.Fatalf("revision = %+v, want it left as %s with no credential", r, c.state)
			}
			if got := m.scanRow(t); got.state != "succeeded" || got.revision == nil || *got.revision != r.id {
				t.Fatalf("scan = %+v, want succeeded on the revision", got)
			}
		})
	}
}

// A soft deleted artifact fails the scan.
func TestAScanOfAModelOfASoftDeletedArtifactFails(t *testing.T) {
	m := newModelImport(t, importOptions{models: modelOnly, artifactState: "deleted"}, oneModel("main"))
	m.finish(t)
	m.wantFailedAndUntouched(t, "scanned")
}

// With no default storage and no vfolder the scan fails and the revision stays as it was.
func TestAScanOfAModelWithNoDefaultStorageFails(t *testing.T) {
	m := newModelImport(t, importOptions{models: modelOnly, noStorage: true}, oneModel("main"))
	m.finish(t)
	got := m.scanRow(t)
	if got.state != "failed" || got.credential != nil || got.revision != nil {
		t.Fatalf("scan = %+v, want failed with no credential and no revision", got)
	}
	var revisions int
	if err := m.pool.QueryRow(m.ctx, `SELECT count(*) FROM artifact_revisions`).Scan(&revisions); err != nil || revisions != 0 {
		t.Fatalf("revisions = %d, %v, want none: the report was rolled back", revisions, err)
	}
}

// A vfolder that was asked for and is deleted fails the scan; the files do not go to the shared storage.
func TestAScanOfAModelWhoseVFolderIsGoneFails(t *testing.T) {
	m := newModelImport(t, importOptions{models: modelOnly, gone: true, revisionState: "scanned"}, oneModel("main"))
	m.finish(t)
	m.wantFailedAndUntouched(t, "scanned")
}

// A report with no revision of the model, or with several of it when none is named, fails the scan.
func TestAScanOfAModelThatFindsNoSingleRevisionFails(t *testing.T) {
	many := artifactregistry.ScanReport{Artifacts: []artifactregistry.ScannedArtifact{{
		Type: "model", Name: "org/model", Revisions: []artifactregistry.ScannedRevision{{Version: "main"}, {Version: "v2"}},
	}}}
	for name, c := range map[string]struct {
		models string
		report artifactregistry.ScanReport
	}{
		"the version asked for is not there": {`{"models":[{"model_id":"org/model","revision":"v2"}]}`, oneModel("main")},
		"several revisions and none named":   {modelOnly, many},
	} {
		t.Run(name, func(t *testing.T) {
			m := newModelImport(t, importOptions{models: c.models}, c.report)
			m.finish(t)
			got := m.scanRow(t)
			if got.state != "failed" || got.credential != nil || got.revision != nil {
				t.Fatalf("scan = %+v, want failed", got)
			}
			var requested int
			if err := m.pool.QueryRow(m.ctx, `SELECT count(*) FROM artifact_revisions WHERE desired_state IS NOT NULL`).Scan(&requested); err != nil || requested != 0 {
				t.Fatalf("revisions with a request = %d, %v, want none", requested, err)
			}
		})
	}
}

// The model id matches without regard to case.
func TestAScanOfAModelMatchesTheModelIDWithoutCase(t *testing.T) {
	m := newModelImport(t, importOptions{models: `{"models":[{"model_id":"ORG/Model"}]}`}, oneModel("main"))
	m.finish(t)
	if got := m.scanRow(t); got.state != "succeeded" || got.revision == nil {
		t.Fatalf("scan = %+v, want succeeded on the revision", got)
	}
}

// A scan that fails on its timeout lets go of the credential.
func TestAScanOfAModelThatTimesOutLetsGoOfTheCredential(t *testing.T) {
	m := newModelImport(t, importOptions{models: modelOnly}, oneModel("main"))
	if _, err := m.pool.Exec(m.ctx, `DELETE FROM runtime_objects`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.pool.Exec(m.ctx, `UPDATE artifact_registry_scans SET updated_at = now() - interval '2 hours'`); err != nil {
		t.Fatal(err)
	}
	done, err := m.store.Fail(m.ctx, []uuid.UUID{m.scan}, time.Hour)
	if err != nil || len(done) != 1 {
		t.Fatalf("Fail = %v, %v, want the scan", done, err)
	}
	if got := m.scanRow(t); got.state != "failed" || got.credential != nil {
		t.Fatalf("scan = %+v, want failed with no credential", got)
	}
}

// The request to the Storage Proxy reads with the credential the scan names.
func TestAScanRequestCarriesTheCredentialOfTheScanElseTheRegistry(t *testing.T) {
	m := newModelImport(t, importOptions{models: modelOnly}, oneModel("main"))
	reqs, err := m.store.Requests(m.ctx, []uuid.UUID{m.scan})
	if err != nil || len(reqs) != 1 || reqs[0].CredentialID == nil || *reqs[0].CredentialID != m.credential {
		t.Fatalf("Requests = %+v, %v, want the credential of the scan", reqs, err)
	}
	if _, err := m.pool.Exec(m.ctx, `UPDATE artifact_registry_scans SET credential_id = NULL`); err != nil {
		t.Fatal(err)
	}
	reqs, err = m.store.Requests(m.ctx, []uuid.UUID{m.scan})
	if err != nil || len(reqs) != 1 || reqs[0].CredentialID != nil {
		t.Fatalf("Requests = %+v, %v, want no credential: the registry has none", reqs, err)
	}
}
