package recipestore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
)

func TestTheSuggestionAddsTheApprovedReplicasToEachScope(t *testing.T) {
	e := newEnv(t)
	group := e.group(t, "h", e.h100, nil)
	dep, revision, replicas := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.exec(t, `INSERT INTO deployments (id, name, project_id, domain_id, resource_group_id, owner_id, creator_id, state, desired_state, replica_count, state_changed_at, updated_at)
		VALUES ($1::uuid, $1::uuid::text, $2, $3, $4, $5, $5, 'ready', 'ready', 2, now(), now())`, dep, e.project, e.domain, group, e.user)
	e.exec(t, `INSERT INTO deployment_revisions (id, deployment_id, revision_number, termination_grace_period) VALUES ($1, $2, 1, 0)`, revision, dep)
	e.exec(t, `INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		SELECT $1, id, 3 FROM resource_slot_types WHERE slot_name = 'cpu'`, revision)
	e.exec(t, `INSERT INTO replica_groups (id, deployment_id, current_revision_id, state, state_changed_at, approved_replica_count) VALUES ($1, $2, $3, 'ready', now(), 2)`, replicas, dep, revision)

	require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		got, err := recipestore.ReplicasOf(t.Context(), e.store, tx, recipestore.ReplicaOwners{User: e.user, Project: e.project, Domain: e.domain})
		if err != nil {
			return err
		}
		require.Len(t, got.Occupied, 3)
		require.Len(t, got.Sessions, 3)
		for _, line := range got.Occupied {
			require.True(t, strings.HasSuffix(line, " cpu 6.000000"), line)
		}
		for _, line := range got.Sessions {
			require.True(t, strings.HasSuffix(line, " 2"), line)
		}
		return nil
	}))
}
