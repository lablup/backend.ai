package migrate_test

import (
	"database/sql"
	"strings"
	"testing"
)

const frontendIngressStep = "ingress_frontends_ingress"

// openWithFrontends returns a database before the step with a frontend of each backend of
// insertIngressTargets.
func openWithFrontends(t *testing.T) *sql.DB {
	t.Helper()
	db := openBefore(t, ingressesStep)
	insertIngressTargets(t, db)
	mustUpThrough(t, db, ingressesStep)
	mustExec(t, db, `WITH n AS (SELECT public.uuid_generate_v7() AS id, b.id AS backend FROM public.ingress_backends b),
		g AS (SELECT id FROM public.ingress_gateway_groups WHERE is_default AND purpose = 'public'),
		s AS (INSERT INTO public.ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
			SELECT g.id, replace(n.id::text, '-', ''), n.id FROM g, n),
		p AS (INSERT INTO public.ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT g.id, 443, n.id FROM g, n)
		INSERT INTO public.ingress_frontends (id, ingress_backend_id, ingress_gateway_group_id, subdomain, port)
		SELECT n.id, n.backend, g.id, replace(n.id::text, '-', ''), 443 FROM g, n`)
	return db
}

// Each frontend takes the ingress of its backend and keeps its address.
func TestMigration0136IngressFrontendsMigrationTakeTheIngressOfTheirBackend(t *testing.T) {
	t.Parallel()
	db := openWithFrontends(t)
	before := queryText(t, db, `SELECT string_agg(concat_ws(' ', f.id, b.ingress_id, f.ingress_gateway_group_id, f.subdomain, f.port, f.updated_at), ',' ORDER BY f.id)
		FROM public.ingress_frontends f JOIN public.ingress_backends b ON b.id = f.ingress_backend_id`)

	mustUpThrough(t, db, frontendIngressStep)

	wantText(t, db, before, `SELECT string_agg(concat_ws(' ', id, ingress_id, ingress_gateway_group_id, subdomain, port, updated_at), ',' ORDER BY id)
		FROM public.ingress_frontends`)
	wantText(t, db, "3", `SELECT count(DISTINCT ingress_id)::text FROM public.ingress_frontends`)
}

// A frontend whose backend has no row stops the run, which changes nothing.
func TestMigration0136IngressFrontendsMigrationStops(t *testing.T) {
	t.Parallel()
	db := openWithFrontends(t)
	orphan := queryText(t, db, `SELECT id::text FROM public.ingress_frontends ORDER BY id LIMIT 1`)
	mustExec(t, db, `SET session_replication_role = replica;
		UPDATE public.ingress_frontends SET ingress_backend_id = gen_random_uuid() WHERE id = '`+orphan+`';
		SET session_replication_role = origin`)

	err := upThrough(t, db, frontendIngressStep)
	if err == nil || !strings.Contains(err.Error(), "ingress frontends whose ingress backend has no row: "+orphan) {
		t.Fatalf("up = %v, want the frontend %s", err, orphan)
	}
	wantText(t, db, "3", `SELECT count(ingress_backend_id)::text FROM public.ingress_frontends`)

	mustExec(t, db, `DELETE FROM public.ingress_frontends WHERE id = '`+orphan+`'`)
	mustUpThrough(t, db, frontendIngressStep)
	wantText(t, db, "2", `SELECT count(ingress_id)::text FROM public.ingress_frontends`)
}
