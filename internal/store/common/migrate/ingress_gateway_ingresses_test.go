package migrate_test

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const ingressGatewayIngressesStep = "ingress_gateway_ingresses"

// gatewayUses is a group with an ingress gateway in the cluster of one deployment, a second group
// with one there, and ingresses of the deployment around them.
type gatewayUses struct {
	web, vpn string
	// ingresses names each ingress by how it uses the group web.
	ingresses map[string]string
}

func insertGatewayUses(t *testing.T, db *sql.DB) gatewayUses {
	t.Helper()
	db.SetMaxOpenConns(1)
	env := queryID(t, db, `INSERT INTO public.execution_environments (name, kind) VALUES ('e1', 'fake') RETURNING id`)
	other := queryID(t, db, `INSERT INTO public.execution_environments (name, kind) VALUES ('e2', 'fake') RETURNING id`)
	deployment, resourceGroup := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	mustExec(t, db, `SET session_replication_role = replica`)
	mustExec(t, db, `INSERT INTO public.resource_groups (id, name, execution_environment_id, scheduling_profile_id) VALUES ($1, 'rg', $2, gen_random_uuid())`, resourceGroup, env)
	mustExec(t, db, `INSERT INTO public.deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count)
		VALUES ($1, 'd', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), $2, 'ready', 'ready', now(), now(), 1)`, deployment, resourceGroup)
	mustExec(t, db, `SET session_replication_role = origin`)
	group := func(name string) string {
		return queryID(t, db, `INSERT INTO public.ingress_gateway_groups (name, purpose, network) VALUES ($1, 'public', 'external') RETURNING id`, name)
	}
	node := func(typ, id string) {
		mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, typ, id)
	}
	gateway := func(name, group, cluster string) string {
		id := queryID(t, db, `INSERT INTO public.ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
			VALUES ($1, $2, 'kubernetes', 'bai', $3) RETURNING id`, group, cluster, name)
		node("ingress_gateway", id)
		return id
	}
	node("deployment", deployment)
	groups := map[string]string{"web": group("web"), "vpn": group("vpn")}
	out := gatewayUses{web: gateway("web", groups["web"], env), vpn: gateway("vpn", groups["vpn"], env), ingresses: map[string]string{}}
	gateway("elsewhere", groups["web"], other)
	port := 8000
	for _, c := range []struct {
		name, group, previous, state string
		url                          any
	}{
		{"current", "web", "", "applied", "https://a"},
		{"releasing", "web", "", "releasing", nil},
		{"open previous", "vpn", "web", "pending", "https://b"},
		{"unwritten previous", "vpn", "web", "pending", nil},
	} {
		port++
		ingress := queryID(t, db, `INSERT INTO public.ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id`, deployment)
		node("ingress", ingress)
		out.ingresses[c.name] = ingress
		var previous, previousSubdomain, previousPort any
		if c.previous != "" {
			previous, previousSubdomain, previousPort = groups[c.previous], "old-"+strings.ReplaceAll(c.name, " ", "-"), 443
		}
		mustExec(t, db, `INSERT INTO public.ingress_backends (entity_type, entity_id, port, ingress_id) VALUES ('deployment', $1, $2, $3)`, deployment, port, ingress)
		// A frontend and the rows that hold its current and previous names are written at once.
		mustExec(t, db, `WITH f AS (INSERT INTO public.ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state, url,
					previous_ingress_gateway_group_id, previous_subdomain, previous_port)
				VALUES ($1, $2, $3::text, 443, $4, $5, $6::uuid, $7::text, $8::integer) RETURNING id, ingress_gateway_group_id, previous_ingress_gateway_group_id),
			s AS (INSERT INTO public.ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
				SELECT ingress_gateway_group_id, $3::text, id FROM f
				UNION ALL SELECT previous_ingress_gateway_group_id, $7::text, id FROM f WHERE previous_ingress_gateway_group_id IS NOT NULL)
			INSERT INTO public.ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id)
			SELECT ingress_gateway_group_id, 443, id FROM f
			UNION ALL SELECT previous_ingress_gateway_group_id, 443, id FROM f WHERE previous_ingress_gateway_group_id IS NOT NULL`,
			ingress, groups[c.group], strings.ReplaceAll(c.name, " ", "-"), c.state, c.url, previous, previousSubdomain, previousPort)
	}
	return out
}

// gatewayIngresses is the ingresses the ingress gateway owns and governs.
func gatewayIngresses(t *testing.T, db *sql.DB, gateway string) []string {
	t.Helper()
	return sortedColumn(t, db, `SELECT i.entity_id::text FROM public.virtual_entities s
		JOIN public.entity_memberships m ON m.virtual_entity_id = s.id AND NOT m.capped
		JOIN public.virtual_entities i ON i.id = m.member_entity_id AND i.entity_type = 'ingress'
		JOIN public.scope_bindings b ON b.virtual_entity_id = i.id AND b.scope_entity_id = s.id AND b.permission_cap IS NULL
		WHERE s.entity_type = 'ingress_gateway' AND s.entity_id = $1`, gateway)
}

// Each ingress joins the ingress gateways its frontends use, and a second run of the statements
// changes nothing.
func TestMigration0150IngressGatewayIngressesMigration(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressGatewayIngressesStep)
	uses := insertGatewayUses(t, db)
	want := map[string][]string{
		uses.web: {uses.ingresses["current"], uses.ingresses["releasing"], uses.ingresses["open previous"]},
		uses.vpn: {uses.ingresses["open previous"], uses.ingresses["unwritten previous"]},
	}
	check := func(when string) {
		for gateway, ingresses := range want {
			slices.Sort(ingresses)
			if got := gatewayIngresses(t, db, gateway); !slices.Equal(got, ingresses) {
				t.Errorf("%s: ingresses = %q, want %q", when, got, ingresses)
			}
		}
		wantText(t, db, "5", `SELECT count(*)::text FROM public.entity_memberships m JOIN public.virtual_entities n ON n.id = m.member_entity_id
			WHERE n.entity_type = 'ingress'`)
	}

	mustUpThrough(t, db, ingressGatewayIngressesStep)
	check("run")
	applyAgain(t, db, ingressGatewayIngressesStep)
	check("second run")
}

func TestMigration0150IngressGatewayIngressesMigrationStops(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressGatewayIngressesStep)
	uses := insertGatewayUses(t, db)
	mustExec(t, db, `DELETE FROM public.virtual_entities WHERE entity_type = 'ingress' AND entity_id = $1`, uses.ingresses["current"])

	err := upThrough(t, db, ingressGatewayIngressesStep)
	if err == nil || !strings.Contains(err.Error(), uses.ingresses["current"]+" "+uses.web) {
		t.Fatalf("migration = %v, want it to stop on the ingress with no node", err)
	}
	wantText(t, db, "0", `SELECT count(*)::text FROM public.scope_bindings b JOIN public.virtual_entities s ON s.id = b.scope_entity_id
		WHERE s.entity_type = 'ingress_gateway'`)
}
