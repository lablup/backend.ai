package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// A change of where the routes of a resource group go waits for a claim of an address in the
// group and is refused once the claim is committed.
func TestAChangeOfTheClusterOrTheNamespaceWaitsForAClaim(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		path, body string
	}{
		"cluster":   {path: "/v2/resource-groups/$group", body: `{"execution_environment_id":"$other"}`},
		"namespace": {path: "/v2/execution-environments/$cluster", body: `{"namespace":"other"}`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newIngressFrontendFixture(t)
			f.allowWeb()
			ctx := t.Context()
			rows := ingressFrontendRows{t: t, pool: f.pool}
			_, err := f.pool.Exec(ctx, `TRUNCATE ingress_frontends, ingress_frontend_subdomains, ingress_frontend_ports CASCADE`)
			require.NoError(t, err)
			node := func(kind entity.Type, id uuid.UUID) uuid.UUID {
				require.NoError(t, pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
					return graph.New().ProvisionGlobal(ctx, tx, entity.RuntimeID{Type: kind, UUID: id})
				}))
				return id
			}
			cluster := func(name string) uuid.UUID {
				return node(entity.ExecutionEnvironmentKind{}.Type(),
					rows.scan(`INSERT INTO execution_environments (name, kind) VALUES ($1, 'fake') RETURNING id`, name))
			}
			held, other := cluster("held"), cluster("other")
			group := node(entity.ResourceGroupKind{}.Type(), rows.scan(`UPDATE resource_groups SET execution_environment_id = $1 RETURNING id`, held))

			claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
			require.NoError(t, err)
			tx, err := f.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(context.Background()) }()
			port := 8000
			_, err = claim.Create(ctx, tx, ingressclaim.Input{
				Target: f.mine, Group: entity.RuntimeID{Type: "ingress_gateway_group", UUID: f.web},
				Protocol: ingressclaim.ProtocolHTTP, TargetPort: &port,
			})
			require.NoError(t, err)

			path := replaced(c.path, group, held, other)
			changed := make(chan reply, 1)
			go func() {
				changed <- as(t, "admin").do(http.MethodPatch, f.base+path, replaced(c.body, group, held, other))
			}()
			for waiting := false; !waiting; {
				select {
				case r := <-changed:
					t.Fatalf("the change did not wait for the claim: %d %v", r.status, r.body)
				default:
				}
				require.NoError(t, f.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting))
			}
			require.NoError(t, tx.Commit(ctx))
			wantStatus(t, "the change after the claim", <-changed, http.StatusConflict)
		})
	}
}

func replaced(s string, group, cluster, other uuid.UUID) string {
	return strings.NewReplacer("$group", group.String(), "$cluster", cluster.String(), "$other", other.String()).Replace(s)
}
