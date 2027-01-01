package migrate_test

import (
	"fmt"
	"testing"
)

const (
	sgGroup   = "0192a1b2-0720-7000-8000-000000000001"
	sgOther   = "0192a1b2-0720-7000-8000-000000000002"
	sgVolIn   = "0192a1b2-0720-7000-8000-000000000011"
	sgVolFree = "0192a1b2-0720-7000-8000-000000000012"
)

func TestMigration0074StorageGraphMakesTheNodesAndTheGroupOwnsItsVolumes(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "storage_graph")
	mustExec(t, db, `INSERT INTO public.storage_groups (id, name) VALUES ($1, 'g1'), ($2, 'g2')`, sgGroup, sgOther)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('storage_group', $1)`, sgGroup)
	mustExec(t, db, `INSERT INTO public.storage_volumes (id, name, storage_group_id) VALUES ($1, 'in', $2), ($3, 'free', NULL)`, sgVolIn, sgGroup, sgVolFree)
	mustUpThrough(t, db, "storage_graph")

	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'storage_group'`); n != 2 {
		t.Errorf("storage group nodes = %d, want 2", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'storage_volume'`); n != 2 {
		t.Errorf("storage volume nodes = %d, want 2", n)
	}
	owns := `SELECT count(*) FROM public.entity_memberships em
		JOIN public.virtual_entities s ON s.id = em.virtual_entity_id
		JOIN public.virtual_entities m ON m.id = em.member_entity_id
		WHERE s.entity_type = '%s' AND m.entity_type = 'storage_volume' AND m.entity_id = '%s' AND NOT em.capped`
	if n := count(t, db, fmt.Sprintf(owns, "storage_group", sgVolIn)); n != 1 {
		t.Errorf("the group owns the volume %d times, want 1", n)
	}
	if n := count(t, db, fmt.Sprintf(owns, "storage_group", sgVolFree)); n != 0 {
		t.Errorf("a volume with no group is owned by a group %d times, want 0", n)
	}
	for _, id := range []string{sgVolIn, sgVolFree} {
		if n := count(t, db, fmt.Sprintf(owns, "global", id)); n != 1 {
			t.Errorf("the global scope owns the volume %s %d times, want 1", id, n)
		}
		if n := count(t, db, fmt.Sprintf(owns, "storage_volume", id)); n != 1 {
			t.Errorf("the volume %s owns itself %d times, want 1", id, n)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM public.scope_bindings b
		JOIN public.virtual_entities v ON v.id = b.virtual_entity_id AND v.entity_type = 'storage_volume' AND v.entity_id = '`+sgVolIn+`'
		JOIN public.virtual_entities s ON s.id = b.scope_entity_id AND s.entity_type = 'storage_group' AND s.entity_id = '`+sgGroup+`'`); n != 1 {
		t.Errorf("the group governs the volume %d times, want 1", n)
	}
}
