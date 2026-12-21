package migrate_test

import (
	"fmt"
	"testing"
)

const (
	sgGroup    = "0192a1b2-0720-7000-8000-000000000001"
	sgOther    = "0192a1b2-0720-7000-8000-000000000002"
	sgVolIn    = "0192a1b2-0720-7000-8000-000000000011"
	sgVolFree  = "0192a1b2-0720-7000-8000-000000000012"
	sgDomain   = "0192a1b2-0720-7000-8000-0000000000d1"
	sgPolicyID = "0192a1b2-0720-7000-8000-0000000000e1"
)

func TestStorageGraphMakesTheNodesAndTheGroupOwnsItsVolumes(t *testing.T) {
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

func TestStorageGraphSharesTheAssignedGroupRead(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "storage_graph")
	mustExec(t, db, `INSERT INTO public.storage_groups (id, name) VALUES ($1, 'g1')`, sgGroup)
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`SET LOCAL session_replication_role = replica`,
		`INSERT INTO public.storage_policies (id, name) VALUES ('` + sgPolicyID + `', 'p')`,
		`INSERT INTO public.domain_storage_group_assignments (domain_id, storage_group_id, storage_policy_id) VALUES ('` + sgDomain + `', '` + sgGroup + `', '` + sgPolicyID + `')`,
		`INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '` + sgDomain + `')`,
	} {
		if _, err := tx.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	mustUpThrough(t, db, "storage_graph")

	share := `SELECT count(*) FROM public.entity_memberships em
		JOIN public.virtual_entities s ON s.id = em.virtual_entity_id AND s.entity_type = 'domain' AND s.entity_id = '` + sgDomain + `'
		JOIN public.virtual_entities m ON m.id = em.member_entity_id AND m.entity_type = 'storage_group' AND m.entity_id = '` + sgGroup + `'
		JOIN public.entity_membership_caps c ON c.membership_id = em.id AND c.permission = 1 AND c.all_fields
		WHERE em.capped`
	if n := count(t, db, share); n != 1 {
		t.Errorf("the domain holds %d READ shares of the group, want 1", n)
	}
}
