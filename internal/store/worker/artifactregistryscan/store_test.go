package workerartifactregistryscan_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	workerartifactregistryscan "github.com/lablup/backend.ai/internal/store/worker/artifactregistryscan"
)

func TestAScanBeginsThenFinishesWithTheArtifactsItFound(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workerartifactregistryscan.New(pool)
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
	store, err := workerartifactregistryscan.New(pool)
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
