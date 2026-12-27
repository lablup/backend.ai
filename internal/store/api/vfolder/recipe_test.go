package vfolderstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func TestARecipeDoesNotRefuseThePurgeRequestOfAVFolder(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	single, bulk := w.readyVFolder(t, w.project, vol), w.readyVFolder(t, w.project, vol)
	w.exec(t, `WITH r AS (INSERT INTO recipes (name, kind, scope_type) VALUES ('r', 'session', 'public') RETURNING id),
		v AS (INSERT INTO recipe_revisions (recipe_id, number) SELECT id, 1 FROM r RETURNING id)
		INSERT INTO recipe_references (revision_id, location, kind, vfolder_id)
		SELECT v.id, f.location, 'vfolder', f.id FROM v, (VALUES ('inputs.a', $1::uuid), ('inputs.b', $2::uuid)) AS f(location, id)`,
		single.UUID(), bulk.UUID())
	for _, id := range []entity.VFolderID{single, bulk} {
		if _, err := s.SoftDelete(w.admin, id); err != nil {
			t.Fatal(err)
		}
	}

	requested, err := s.Purge(w.admin, single, vfolder.PurgeOptions{})
	if err != nil || requested.DesiredState != lifecycle.DesiredPurged {
		t.Fatalf("Purge = %+v, %v", requested, err)
	}
	res, err := s.PartialBulkPurge(w.admin, []entity.VFolderID{bulk}, vfolder.PurgeOptions{})
	if err != nil || len(res.Successes) != 1 {
		t.Fatalf("PartialBulkPurge = %+v, %v", res, err)
	}
}
