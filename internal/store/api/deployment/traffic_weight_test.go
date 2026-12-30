package deploymentstore_test

import (
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// A ratio written after a wait for the lock is later than the time the ratio before was recorded
// applied during that wait.
func TestAGroupWeightIsWrittenAtTheTimeAfterTheLock(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	target := e.replicaGroup(t, d.ID, e.revision(t, d.ID, 2))
	e.exec(t, `UPDATE replica_groups SET traffic_weight = 0 WHERE id = $1`, target)
	e.exec(t, `UPDATE deployments SET strategy = 'blue_green', strategy_settings = '{}', target_replica_group_id = $2 WHERE id = $1`, d.ID.UUID(), target)

	// Holds the lock of the deployment, as the record of the addresses does.
	record, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = record.Rollback(t.Context()) }()
	if _, err := record.Exec(t.Context(), `SELECT id FROM deployments WHERE id = $1 FOR NO KEY UPDATE`, d.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	promoted := make(chan error, 1)
	go func() {
		_, err := e.store.UpdateGroupWeight(e.admin, entity.NewID[deployment.ReplicaGroupKind](target), 40)
		promoted <- err
	}()
	for start := time.Now(); e.count(t, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 0; {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the change of the weight did not wait for the lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := record.Exec(t.Context(), `UPDATE deployments SET traffic_applied_at = clock_timestamp() WHERE id = $1`, d.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if err := record.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-promoted; err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM replica_groups g JOIN deployments d ON d.id = g.deployment_id
		WHERE g.id = $1 AND g.traffic_weight_changed_at > d.traffic_applied_at`, target); n != 1 {
		t.Fatal("the new ratio reads as applied")
	}
}

// A ratio no frontend waits for is recorded applied at its write.
func TestAGroupWeightWithNoFrontendIsAppliedAtOnce(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "no-port"})
	if err != nil {
		t.Fatal(err)
	}
	target := e.replicaGroup(t, d.ID, e.revision(t, d.ID, 2))
	e.exec(t, `UPDATE replica_groups SET traffic_weight = 0 WHERE id = $1`, target)
	e.exec(t, `UPDATE deployments SET strategy = 'blue_green', strategy_settings = '{}', target_replica_group_id = $2 WHERE id = $1`, d.ID.UUID(), target)
	if _, err := e.store.UpdateGroupWeight(e.admin, entity.NewID[deployment.ReplicaGroupKind](target), 40); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM replica_groups g JOIN deployments d ON d.id = g.deployment_id
		WHERE g.id = $1 AND d.traffic_applied_at = (SELECT max(o.traffic_weight_changed_at) FROM replica_groups o WHERE o.deployment_id = d.id)`, target); n != 1 {
		t.Fatal("the ratio is not recorded applied at its write")
	}
}
