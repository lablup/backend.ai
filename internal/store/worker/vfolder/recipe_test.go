package workervfolder_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

func TestPurgeOfAVFolderARecipeNamesEmptiesTheDefault(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := newVFolder(t, pool, shape{"deleted", "purged", true})
	var revision uuid.UUID
	err := pool.QueryRow(t.Context(), `WITH r AS (INSERT INTO recipes (name, kind, scope_type, updated_at)
			VALUES ('r', 'session', 'public', '2020-01-01') RETURNING id),
		v AS (INSERT INTO recipe_revisions (recipe_id, number) SELECT id, 1 FROM r RETURNING id),
		c AS (INSERT INTO recipe_configurations (revision_id, name, rank, device_condition)
			SELECT id, 'c', 1, 'cpu' FROM v RETURNING id, revision_id),
		s AS (INSERT INTO recipe_device_supports (revision_id, configuration_id, status, verified_at)
			SELECT revision_id, id, 'verified', '2020-01-01' FROM c),
		f AS (INSERT INTO recipe_references (revision_id, location, kind, vfolder_id)
			SELECT revision_id, 'inputs.data', 'vfolder', $1 FROM c)
		SELECT revision_id FROM c`, id.UUID()).Scan(&revision)
	if err != nil {
		t.Fatal(err)
	}
	state := func() string {
		var out string
		if err := pool.QueryRow(t.Context(), `SELECT concat_ws('|', r.updated_at, s.status, s.verified_at)
			FROM recipe_revisions v JOIN recipes r ON r.id = v.recipe_id JOIN recipe_device_supports s ON s.revision_id = v.id
			WHERE v.id = $1`, revision).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := state()

	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	ids := []entity.VFolderID{id}
	if _, err := s.BeginPurge(ctx, lifecycle.StateDeleted, ids); err != nil {
		t.Fatal(err)
	}
	if res, err := s.Purge(ctx, ids); err != nil || len(res.Purged) != 1 {
		t.Fatalf("purge = %+v, %v", res, err)
	}

	var kind string
	var vfolder *uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT kind, vfolder_id FROM recipe_references WHERE revision_id = $1 AND location = 'inputs.data'`,
		revision).Scan(&kind, &vfolder); err != nil {
		t.Fatal(err)
	}
	if kind != "vfolder" || vfolder != nil {
		t.Errorf("reference = %s %v, want a vfolder row with no vfolder", kind, vfolder)
	}
	if after := state(); after != before {
		t.Errorf("recipe = %s, want %s", after, before)
	}
}
