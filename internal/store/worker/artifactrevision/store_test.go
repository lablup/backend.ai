package workerartifactrevision_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	workerartifactrevision "github.com/lablup/backend.ai/internal/store/worker/artifactrevision"
)

func TestBeginImportThenFinishMovesTheRevisionToAvailable(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workerartifactrevision.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	var registry, artifact, id uuid.UUID
	q := func(sql string, dest *uuid.UUID, args ...any) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	q(`INSERT INTO artifact_registries (name, type, url) VALUES ('r', 'huggingface', 'https://hf.co') RETURNING id`, &registry)
	q(`INSERT INTO artifacts (type, name, registry_id) VALUES ('model', 'm', $1) RETURNING id`, &artifact, registry)
	q(`INSERT INTO artifact_revisions (artifact_id, version, state, desired_state, import_id)
		VALUES ($1, 'v1', 'scanned', 'available', gen_random_uuid()) RETURNING id`, &id, artifact)

	rules := artifactrevision.Rules(false)
	begin := ruleOf(t, rules, "begin_import")
	cands, err := store.Candidates(ctx, begin, artifactrevision.Window{Base: time.Hour, Maximum: time.Hour, Limit: 10})
	if err != nil || !slices.Equal(cands, []uuid.UUID{id}) {
		t.Fatalf("Candidates(begin_import) = %v, %v, want the revision", cands, err)
	}
	moved, err := store.Apply(ctx, begin, cands)
	if err != nil || !slices.Equal(moved, []uuid.UUID{id}) {
		t.Fatalf("Apply(begin_import) = %v, %v", moved, err)
	}
	rows, err := store.Current(ctx, []uuid.UUID{id})
	if err != nil || len(rows) != 1 || rows[0].State != artifactrevision.StatePulling {
		t.Fatalf("Current() = %+v, %v, want pulling", rows, err)
	}
}

func ruleOf(t *testing.T, rules []artifactrevision.Rule, phase string) artifactrevision.Rule {
	t.Helper()
	for _, r := range rules {
		if r.Transition.Phase == phase {
			return r
		}
	}
	t.Fatalf("no rule of the phase %s", phase)
	return artifactrevision.Rule{}
}
