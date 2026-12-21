package workerartifactrevision_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	workerartifactrevision "github.com/lablup/backend.ai/internal/store/worker/artifactrevision"
)

type env struct {
	pool  *pgxpool.Pool
	store *workerartifactrevision.Store
	ctx   context.Context
	rules []artifactrevision.Rule
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	store, err := workerartifactrevision.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	return env{pool: pool, store: store, ctx: requestctx.WithActor(t.Context(), requestctx.WorkerActor()), rules: artifactrevision.Rules(false)}
}

// seedState is the state, the request and the import id of a seeded revision.
type seedState struct {
	state, desired string
	importID       *uuid.UUID
}

// seed inserts a registry, an artifact and a revision in the state with the request and the
// import id, and returns the revision id.
func (e env) seed(t *testing.T, name string, st seedState) uuid.UUID {
	t.Helper()
	var registry, artifact, id uuid.UUID
	q := func(sql string, dest *uuid.UUID, args ...any) {
		t.Helper()
		if err := e.pool.QueryRow(e.ctx, sql, args...).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	q(`INSERT INTO artifact_registries (name, type, url) VALUES ($1, 'huggingface', 'https://hf.co') RETURNING id`, &registry, name)
	q(`INSERT INTO artifacts (type, name, registry_id, readonly, state) VALUES ('model', $1, $2, false, 'ready') RETURNING id`, &artifact, name, registry)
	q(`INSERT INTO artifact_revisions (artifact_id, version, state, desired_state, import_id)
		VALUES ($1, 'v1', $2, NULLIF($3, ''), $4) RETURNING id`, &id, artifact, st.state, st.desired, st.importID)
	return id
}

func (e env) rule(t *testing.T, phase string, from artifactrevision.State) artifactrevision.Rule {
	t.Helper()
	for _, r := range e.rules {
		if r.Transition.Phase == phase && r.Transition.From == from {
			return r
		}
	}
	t.Fatalf("no rule of the phase %s from %s", phase, from)
	return artifactrevision.Rule{}
}

// step finds the candidates of rule, applies it and returns the revisions it moved.
func (e env) step(t *testing.T, rule artifactrevision.Rule) []uuid.UUID {
	t.Helper()
	w := artifactrevision.Window{Base: time.Hour, Maximum: time.Hour, Limit: 10}
	cands, err := e.store.Candidates(e.ctx, rule, w)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := e.store.Apply(e.ctx, rule, cands)
	if err != nil {
		t.Fatal(err)
	}
	return moved
}

func (e env) objectKeys(t *testing.T, id uuid.UUID) []string {
	t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT external_kind || '/' || external_id FROM runtime_objects WHERE target_id = $1 ORDER BY 1`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			t.Fatal(err)
		}
		out = append(out, k)
	}
	return out
}

func TestAnImportRunsFromBeginToFinishAndRegistersItsStorageOperation(t *testing.T) {
	e := newEnv(t)
	importID := uuid.Must(uuid.NewV7())
	id := e.seed(t, "import", seedState{"scanned", "available", &importID})
	e.nameCredential(t, id)

	if moved := e.step(t, e.rule(t, artifactrevision.PhaseBeginImport, artifactrevision.StateScanned)); !slices.Equal(moved, []uuid.UUID{id}) {
		t.Fatalf("begin_import moved %v, want the revision", moved)
	}
	if got, want := e.objectKeys(t, id), []string{"storage_operation/" + importID.String()}; !slices.Equal(got, want) {
		t.Fatalf("runtime objects = %v, want %v", got, want)
	}
	key := artifactrevision.ObjectKey{ImportID: importID, Kind: artifactrevision.ImportObject}
	if err := e.store.Report(e.ctx, key, artifactrevision.ObservedVerifying, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if moved := e.step(t, e.rule(t, artifactrevision.PhaseBeginVerify, artifactrevision.StatePulling)); !slices.Equal(moved, []uuid.UUID{id}) {
		t.Fatalf("begin_verify moved %v, want the revision", moved)
	}
	digest, size := "sha256:abc", int64(42)
	observed, err := json.Marshal(artifactrevision.ImportReport{Digest: &digest, SizeBytes: &size, VerificationResult: json.RawMessage(`{"verifiers":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.Report(e.ctx, key, artifactrevision.ObservedCompleted, observed); err != nil {
		t.Fatal(err)
	}
	if moved := e.step(t, e.rule(t, artifactrevision.PhaseFinishImport, artifactrevision.StateVerifying)); !slices.Equal(moved, []uuid.UUID{id}) {
		t.Fatalf("finish_import moved %v, want the revision", moved)
	}
	var state string
	var desired, gotDigest *string
	var gotSize *int64
	if err := e.pool.QueryRow(e.ctx, `SELECT state, desired_state, digest, size_bytes FROM artifact_revisions WHERE id = $1`, id).
		Scan(&state, &desired, &gotDigest, &gotSize); err != nil {
		t.Fatal(err)
	}
	if state != "available" || desired != nil || gotDigest == nil || *gotDigest != digest || gotSize == nil || *gotSize != size {
		t.Fatalf("after finish_import: state %s, desired %v, digest %v, size %v", state, desired, gotDigest, gotSize)
	}
	e.wantNoCredential(t, id)
}

// nameCredential makes the import of the revision name a new credential.
func (e env) nameCredential(t *testing.T, id uuid.UUID) {
	t.Helper()
	var cred uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO credentials (name, type, secret) VALUES ('import', 'token', 'x') RETURNING id`).Scan(&cred); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE artifact_revisions SET import_credential_id = $1 WHERE id = $2`, cred, id); err != nil {
		t.Fatal(err)
	}
}

// wantNoCredential fails when the import of the revision still names a credential.
func (e env) wantNoCredential(t *testing.T, id uuid.UUID) {
	t.Helper()
	var got *uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `SELECT import_credential_id FROM artifact_revisions WHERE id = $1`, id).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("import_credential_id = %v, want none", got)
	}
}

// A failed import lets go of the credential it named.
func TestAFailedImportLetsGoOfTheCredential(t *testing.T) {
	e := newEnv(t)
	importID := uuid.Must(uuid.NewV7())
	id := e.seed(t, "fail", seedState{"scanned", "available", &importID})
	e.nameCredential(t, id)
	if moved := e.step(t, e.rule(t, artifactrevision.PhaseBeginImport, artifactrevision.StateScanned)); !slices.Equal(moved, []uuid.UUID{id}) {
		t.Fatalf("begin_import moved %v, want the revision", moved)
	}
	key := artifactrevision.ObjectKey{ImportID: importID, Kind: artifactrevision.ImportObject}
	if err := e.store.Report(e.ctx, key, artifactrevision.ObservedFailed, []byte(`{"error":"boom"}`)); err != nil {
		t.Fatal(err)
	}
	if moved := e.step(t, e.rule(t, artifactrevision.PhaseFailPull, artifactrevision.StatePulling)); !slices.Equal(moved, []uuid.UUID{id}) {
		t.Fatalf("fail_pull moved %v, want the revision", moved)
	}
	e.wantNoCredential(t, id)
}

func TestACleanupFinishesToScannedAndClearsThePlaceOfTheFiles(t *testing.T) {
	e := newEnv(t)
	importID := uuid.Must(uuid.NewV7())
	id := e.seed(t, "cleanup", seedState{"available", "scanned", &importID})
	if _, err := e.pool.Exec(e.ctx, `UPDATE artifact_revisions SET storage_prefix = 'p/' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if moved := e.step(t, e.rule(t, artifactrevision.PhaseBeginCleanup, artifactrevision.StateAvailable)); !slices.Equal(moved, []uuid.UUID{id}) {
		t.Fatalf("begin_cleanup moved %v, want the revision", moved)
	}
	if got, want := e.objectKeys(t, id), []string{"storage_operation/" + importID.String() + artifactrevision.CleanupSuffix}; !slices.Equal(got, want) {
		t.Fatalf("runtime objects = %v, want %v", got, want)
	}
	key := artifactrevision.ObjectKey{ImportID: importID, Kind: artifactrevision.CleanupObject}
	if err := e.store.Report(e.ctx, key, artifactrevision.ObservedCleaned, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if moved := e.step(t, e.rule(t, artifactrevision.PhaseFinishCleanup, artifactrevision.StateCleaning)); !slices.Equal(moved, []uuid.UUID{id}) {
		t.Fatalf("finish_cleanup moved %v, want the revision", moved)
	}
	var state string
	var desired, prefix *string
	var gotImport *uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `SELECT state, desired_state, storage_prefix, import_id FROM artifact_revisions WHERE id = $1`, id).
		Scan(&state, &desired, &prefix, &gotImport); err != nil {
		t.Fatal(err)
	}
	if state != "scanned" || desired != nil || prefix != nil || gotImport != nil {
		t.Fatalf("after finish_cleanup: state %s, desired %v, prefix %v, import %v", state, desired, prefix, gotImport)
	}
}

func TestACleanupOfARevisionWithNoImportIDGetsOneAndTheBatchGoesOn(t *testing.T) {
	e := newEnv(t)
	moved := e.seed(t, "moved", seedState{"available", "scanned", nil})
	known := uuid.Must(uuid.NewV7())
	other := e.seed(t, "other", seedState{"available", "scanned", &known})

	rule := e.rule(t, artifactrevision.PhaseBeginCleanup, artifactrevision.StateAvailable)
	got := e.step(t, rule)
	slices.SortFunc(got, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	want := []uuid.UUID{moved, other}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	if !slices.Equal(got, want) {
		t.Fatalf("begin_cleanup moved %v, want both revisions", got)
	}
	var importID *uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `SELECT import_id FROM artifact_revisions WHERE id = $1`, moved).Scan(&importID); err != nil || importID == nil {
		t.Fatalf("import_id = %v, %v, want a new one", importID, err)
	}
	if keys := e.objectKeys(t, moved); !slices.Equal(keys, []string{"storage_operation/" + importID.String() + artifactrevision.CleanupSuffix}) {
		t.Fatalf("runtime objects = %v", keys)
	}
	spec := artifactrevision.StartSpec{
		State: artifactrevision.StateCleaning, Desired: artifactrevision.DesiredScanned,
		Kind: artifactrevision.CleanupObject, Phase: "cleanup_files",
	}
	cands, err := e.store.StartCandidates(e.ctx, spec, nil, artifactrevision.Window{Base: time.Hour, Maximum: time.Hour, Limit: 10})
	if err != nil || len(cands) != 2 {
		t.Fatalf("StartCandidates = %v, %v, want both revisions", cands, err)
	}
	reqs, err := e.store.CleanupRequests(e.ctx, cands)
	if err != nil || len(reqs) != 2 {
		t.Fatalf("CleanupRequests = %v, %v, want two requests", reqs, err)
	}
}

// A vfolder that was deleted leaves both ids NULL (ON DELETE SET NULL), as a revision with no place does.
func TestCleanupKeepsTheFilesOfARevisionWithNoPlaceAndRemovesThoseInANamespace(t *testing.T) {
	e := newEnv(t)
	importID := uuid.Must(uuid.NewV7())
	stored := e.seed(t, "stored", seedState{"cleaning", "scanned", &importID})
	var namespace uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `WITH s AS (
		INSERT INTO artifact_storages (name, type, storage_proxy_name) VALUES ('storage', 'vfs_storage', 'proxy') RETURNING id)
		INSERT INTO storage_namespaces (artifact_storage_id, namespace) SELECT id, 'ns' FROM s RETURNING id`).Scan(&namespace); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE artifact_revisions SET storage_namespace_id = $2 WHERE id = $1`, stored, namespace); err != nil {
		t.Fatal(err)
	}
	other := uuid.Must(uuid.NewV7())
	orphan := e.seed(t, "orphan", seedState{"cleaning", "scanned", &other})
	reqs, err := e.store.CleanupRequests(e.ctx, []uuid.UUID{stored, orphan})
	if err != nil || len(reqs) != 2 {
		t.Fatalf("CleanupRequests = %v, %v, want two requests", reqs, err)
	}
	for _, r := range reqs {
		keep := r.RevisionID == orphan
		if r.KeepFiles != keep {
			t.Errorf("KeepFiles of %s = %v, want %v", r.RevisionID, r.KeepFiles, keep)
		}
	}
}

func TestARevisionThatCannotBeWrittenIsAFailureRowAndTheBatchGoesOn(t *testing.T) {
	e := newEnv(t)
	taken := uuid.Must(uuid.NewV7())
	bad := e.seed(t, "bad", seedState{"scanned", "available", &taken})
	free := uuid.Must(uuid.NewV7())
	good := e.seed(t, "good", seedState{"scanned", "available", &free})
	// Another target already holds the key of the storage operation of bad.
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id)
		VALUES ($1, $2, 'artifact_revision', gen_random_uuid())`, workerartifactrevision.ObjectKind, taken.String()); err != nil {
		t.Fatal(err)
	}

	rule := e.rule(t, artifactrevision.PhaseBeginImport, artifactrevision.StateScanned)
	if moved := e.step(t, rule); !slices.Equal(moved, []uuid.UUID{good}) {
		t.Fatalf("begin_import moved %v, want only the good revision", moved)
	}
	var result, message string
	if err := e.pool.QueryRow(e.ctx, `SELECT result, COALESCE(message, '') FROM transition_history
		WHERE target_id = $1 AND target_type = 'artifact_revision' AND phase = $2`, bad, artifactrevision.PhaseBeginImport).Scan(&result, &message); err != nil {
		t.Fatal(err)
	}
	if result != "failure" || message != "the revision could not be written" {
		t.Fatalf("history row of bad = %q, %q, want a failure with the fixed message", result, message)
	}
	var state string
	if err := e.pool.QueryRow(e.ctx, `SELECT state FROM artifact_revisions WHERE id = $1`, bad).Scan(&state); err != nil || state != "scanned" {
		t.Fatalf("state of bad = %q, %v, want scanned", state, err)
	}
	w := artifactrevision.Window{Base: time.Hour, Maximum: time.Hour, Limit: 10}
	cands, err := e.store.Candidates(e.ctx, rule, w)
	if err != nil || slices.Contains(cands, bad) {
		t.Fatalf("Candidates = %v, %v, want bad left out during the backoff", cands, err)
	}
}

// An import request carries the credential the import names, and the credential of the registry
// when it names none.
func TestImportRequestsCarryTheCredentialOfTheImportElseTheRegistry(t *testing.T) {
	e := newEnv(t)
	importID := uuid.Must(uuid.NewV7())
	named := e.seed(t, "named", seedState{"pulling", "available", &importID})
	otherImport := uuid.Must(uuid.NewV7())
	plain := e.seed(t, "plain", seedState{"pulling", "available", &otherImport})
	var registryCred, userCred uuid.UUID
	for _, c := range []struct {
		name string
		id   *uuid.UUID
	}{{"registry", &registryCred}, {"user", &userCred}} {
		if err := e.pool.QueryRow(e.ctx, `INSERT INTO credentials (name, type, secret) VALUES ($1, 'token', 'x') RETURNING id`, c.name).Scan(c.id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE artifact_registries SET credential_id = $1`, registryCred); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE artifact_revisions SET import_credential_id = $1 WHERE id = $2`, userCred, named); err != nil {
		t.Fatal(err)
	}
	reqs, err := e.store.ImportRequests(e.ctx, []uuid.UUID{named, plain})
	if err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]*uuid.UUID{}
	for _, r := range reqs {
		got[r.RevisionID] = r.RegistryCredential
	}
	if c := got[named]; c == nil || *c != userCred {
		t.Fatalf("credential of the named import = %v, want %v", c, userCred)
	}
	if c := got[plain]; c == nil || *c != registryCred {
		t.Fatalf("credential of the plain import = %v, want the registry %v", c, registryCred)
	}
}
