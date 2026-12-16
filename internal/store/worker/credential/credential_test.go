package workercredential_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	workercredential "github.com/lablup/backend.ai/internal/store/worker/credential"
)

const (
	limit = 10
	hour  = time.Hour
)

func TestACredentialWhosePurgeIsRequestedIsPurgedWithItsRelations(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workercredential.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	var gone, keep, registry uuid.UUID
	insert := `INSERT INTO credentials (name, type, settings, secret, desired_state) VALUES ($1, 'basic', '{}', 'x', $2) RETURNING id`
	if err := pool.QueryRow(ctx, insert, "gone", "purged").Scan(&gone); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, insert, "keep", nil).Scan(&keep); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO container_registries (registry_name, url, type) VALUES ('r', 'https://r', 'docker') RETURNING id`).Scan(&registry); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO container_registry_credentials (credential_id, registry_id) VALUES ($1, $2)`, gone, registry); err != nil {
		t.Fatal(err)
	}
	id := entity.NewID[entity.CredentialKind](gone)
	other := entity.NewID[entity.CredentialKind](keep)

	cands, err := store.BeginPurgeCandidates(ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.CredentialID{id}) {
		t.Fatalf("BeginPurgeCandidates = %v, %v, want the credential", cands, err)
	}
	moved, err := store.BeginPurge(ctx, []entity.CredentialID{id, other})
	if err != nil || !slices.Equal(moved, []entity.CredentialID{id}) {
		t.Fatalf("BeginPurge = %v, %v, want only the requested credential", moved, err)
	}
	rows, err := store.Current(ctx, []entity.CredentialID{id})
	if err != nil || len(rows) != 1 || rows[0].State != lifecycle.StatePurging {
		t.Fatalf("current = %+v, %v, want purging", rows, err)
	}
	res, err := store.Purge(ctx, []entity.CredentialID{id, other})
	if err != nil || !slices.Equal(res.Purged, []entity.CredentialID{id}) {
		t.Fatalf("Purge = %+v, %v, want only the purging credential", res, err)
	}
	var links int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM container_registry_credentials WHERE credential_id = $1`, gone).Scan(&links); err != nil || links != 0 {
		t.Fatalf("links = %d, %v, want none", links, err)
	}
}
