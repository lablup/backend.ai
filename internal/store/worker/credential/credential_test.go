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

// A purging credential that an artifact registry or an artifact storage names waits: it is not
// a candidate, Purge reports it as one with children and deletes nothing, and it is purged once
// the references are gone.
func TestACredentialAnArtifactRefersToWaits(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workercredential.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	var byRegistry, byStorage uuid.UUID
	insert := `INSERT INTO credentials (name, type, settings, secret, state, desired_state) VALUES ($1, 'token', '{}', 'x', 'purging', 'purged') RETURNING id`
	if err := pool.QueryRow(ctx, insert, "by-registry").Scan(&byRegistry); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, insert, "by-storage").Scan(&byStorage); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO artifact_registries (name, type, url, credential_id) VALUES ('hf', 'huggingface', 'https://huggingface.co', $1)`, byRegistry); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO artifact_storages (name, type, storage_proxy_name, credential_id) VALUES ('store', 'object_storage', 'proxy', $1)`, byStorage); err != nil {
		t.Fatal(err)
	}
	ids := []entity.CredentialID{entity.NewID[entity.CredentialKind](byRegistry), entity.NewID[entity.CredentialKind](byStorage)}

	cands, err := store.PurgeCandidates(ctx, hour, hour, limit)
	if err != nil || len(cands) != 0 {
		t.Fatalf("PurgeCandidates = %v, %v, want none while an artifact refers to the credentials", cands, err)
	}
	res, err := store.Purge(ctx, ids)
	if err != nil || len(res.Purged) != 0 || len(res.WithChildren) != 2 {
		t.Fatalf("Purge = %+v, %v, want both waiting", res, err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM credentials WHERE id = ANY($1)`, []uuid.UUID{byRegistry, byStorage}).Scan(&left); err != nil || left != 2 {
		t.Fatalf("credentials left = %d, %v, want 2", left, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM artifact_registries`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM artifact_storages`); err != nil {
		t.Fatal(err)
	}
	res, err = store.Purge(ctx, ids)
	if err != nil || len(res.Purged) != 2 || len(res.WithChildren) != 0 {
		t.Fatalf("Purge after the references went = %+v, %v, want both purged", res, err)
	}
}

// A credential an import request names waits for the purge until the revision no longer names it.
func TestACredentialAnImportNamesWaits(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workercredential.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	var cred, registry, artifact uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO credentials (name, type, settings, secret, state, desired_state) VALUES ('by-import', 'token', '{}', 'x', 'purging', 'purged') RETURNING id`).Scan(&cred); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO artifact_registries (name, type, url) VALUES ('hf', 'huggingface', 'https://huggingface.co') RETURNING id`).Scan(&registry); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO artifacts (type, name, registry_id, readonly, state) VALUES ('model', 'm', $1, false, 'ready') RETURNING id`, registry).Scan(&artifact); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO artifact_revisions (artifact_id, version, state, import_credential_id) VALUES ($1, 'v1', 'scanned', $2)`, artifact, cred); err != nil {
		t.Fatal(err)
	}
	ids := []entity.CredentialID{entity.NewID[entity.CredentialKind](cred)}

	cands, err := store.PurgeCandidates(ctx, hour, hour, limit)
	if err != nil || len(cands) != 0 {
		t.Fatalf("PurgeCandidates = %v, %v, want none while an import names the credential", cands, err)
	}
	res, err := store.Purge(ctx, ids)
	if err != nil || len(res.Purged) != 0 || len(res.WithChildren) != 1 {
		t.Fatalf("Purge = %+v, %v, want it waiting", res, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE artifact_revisions SET import_credential_id = NULL`); err != nil {
		t.Fatal(err)
	}
	res, err = store.Purge(ctx, ids)
	if err != nil || len(res.Purged) != 1 || len(res.WithChildren) != 0 {
		t.Fatalf("Purge after the import let go = %+v, %v, want it purged", res, err)
	}
}

// A credential a scan that imports a model names waits for the purge until the scan lets go.
func TestACredentialAScanNamesWaits(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workercredential.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	var cred, registry uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO credentials (name, type, settings, secret, state, desired_state) VALUES ('by-scan', 'token', '{}', 'x', 'purging', 'purged') RETURNING id`).Scan(&cred); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO artifact_registries (name, type, url) VALUES ('hf', 'huggingface', 'https://huggingface.co') RETURNING id`).Scan(&registry); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO artifact_registry_scans (artifact_registry_id, options, credential_id, import_requested, desired_state, state)
		VALUES ($1, '{}', $2, true, 'succeeded', 'pending')`, registry, cred); err != nil {
		t.Fatal(err)
	}
	ids := []entity.CredentialID{entity.NewID[entity.CredentialKind](cred)}

	cands, err := store.PurgeCandidates(ctx, hour, hour, limit)
	if err != nil || len(cands) != 0 {
		t.Fatalf("PurgeCandidates = %v, %v, want none while a scan names the credential", cands, err)
	}
	res, err := store.Purge(ctx, ids)
	if err != nil || len(res.Purged) != 0 || len(res.WithChildren) != 1 {
		t.Fatalf("Purge = %+v, %v, want it waiting", res, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE artifact_registry_scans SET credential_id = NULL`); err != nil {
		t.Fatal(err)
	}
	res, err = store.Purge(ctx, ids)
	if err != nil || len(res.Purged) != 1 || len(res.WithChildren) != 0 {
		t.Fatalf("Purge after the scan let go = %+v, %v, want it purged", res, err)
	}
}
