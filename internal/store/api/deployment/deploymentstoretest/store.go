// Package deploymentstoretest builds the deployment store and the components of its deployment
// groups, for its own tests, those of another entity that check what its writes take and those
// of the worker app.
package deploymentstoretest

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/store/api/audit"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// noAudit records nothing.
type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// New returns a deployment store over the pool that records no audit entry.
func New(t *testing.T, pool *pgxpool.Pool) *deploymentstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	wake, err := wakeup.New(pool, wakeup.Options{})
	require.NoError(t, err)
	store, err := deploymentstore.New(deploymentstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: noAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	require.NoError(t, err)
	return store
}

// AllowDefaultIngressGatewayGroups lets the domain and the project use the default ingress gateway groups, so
// that a deployment of the project with an HTTP port gets its ingress frontend.
func AllowDefaultIngressGatewayGroups(t *testing.T, pool *pgxpool.Pool, domain, project uuid.UUID) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT g.id, h.entity_type, h.entity_id
		FROM ingress_gateway_groups g, (VALUES ('domain', @domain::uuid), ('project', @project::uuid)) h (entity_type, entity_id)
		WHERE g.is_default
		ON CONFLICT DO NOTHING`, pgx.NamedArgs{"domain": domain, "project": project})
	require.NoError(t, err)
}
