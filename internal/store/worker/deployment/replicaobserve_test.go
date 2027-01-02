package workerdeployment

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

func TestOnlyTheReplicasAReportChangesAreRecorded(t *testing.T) {
	t.Parallel()
	// A replica recorded as ready, with a health check and an allocation.
	row := func(id string, state deployment.ReplicaState) sqlgen.RuntimeReplicasRow {
		return sqlgen.RuntimeReplicasRow{
			RuntimeID: id, State: string(state), Traffic: string(deployment.TrafficActive),
			StartedAt: pgtype.Timestamptz{Valid: true}, Allocated: true, Health: "healthy", HasHealthCheck: true,
		}
	}
	rows := []sqlgen.RuntimeReplicasRow{
		row("same", deployment.ReplicaRunning),
		row("unready", deployment.ReplicaRunning),
		row("gone", deployment.ReplicaRunning),
		row("unknown", deployment.ReplicaRunning),
		row("ended", deployment.ReplicaTerminated),
	}
	report := replicagroup.ReplicaGroupReport{Replicas: []replicagroup.ReplicaReport{
		{ID: "same", State: replicagroup.ReplicaReady},
		{ID: "unready", State: replicagroup.ReplicaRunning},
		{ID: "unknown", State: replicagroup.ReplicaUnknown},
		{ID: "ended", State: replicagroup.ReplicaReady},
		{ID: "new", State: replicagroup.ReplicaPending},
	}}
	var got []string
	group := deployment.ObservedGroup{Gone: map[string]time.Time{"gone": {}}}
	if missing := missingFrom(report, rows); !slices.Equal(missing, []string{"gone"}) {
		t.Errorf("missing = %v, want gone", missing)
	}
	if got := changedBy(deployment.ObservedGroup{}, replicagroup.ReplicaGroupReport{Absent: true}, rows); len(got) != 0 {
		t.Errorf("changed before the wait = %v, want none", got)
	}
	for _, o := range changedBy(group, report, rows) {
		got = append(got, o.runtimeID)
	}
	if want := []string{"unready", "new", "gone"}; !slices.Equal(got, want) {
		t.Errorf("changed = %v, want %v", got, want)
	}
}
