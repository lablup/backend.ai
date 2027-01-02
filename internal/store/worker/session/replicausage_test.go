package workersession_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// sessionless is a replica group an environment runs, whose replicas ask cpu each.
type sessionless struct {
	e                           *sessiontest.Env
	deployment, group, revision uuid.UUID
}

func addSessionless(e *sessiontest.Env, approved, cpu int) sessionless {
	e.T.Helper()
	g := sessionless{e: e, deployment: uuid.Must(uuid.NewV7()), group: uuid.Must(uuid.NewV7()), revision: uuid.Must(uuid.NewV7())}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count, strategy, strategy_settings)
			VALUES (@p1, @p2, @p3, @p4, @p5, @p6, 'ready', 'ready', now(), now(), 1, 'rolling', '{}')`,
			pgx.NamedArgs{"p1": g.deployment, "p2": "d-" + g.deployment.String(), "p3": e.User, "p4": e.Project, "p5": e.Domain, "p6": e.GroupA})
		e.Exec(tx, `INSERT INTO deployment_revisions (id, deployment_id, revision_number, termination_grace_period) VALUES (@p1, @p2, 1, 0)`, pgx.NamedArgs{"p1": g.revision, "p2": g.deployment})
		e.Exec(tx, `INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": g.revision, "p2": e.Slot, "p3": cpu})
		e.Exec(tx, `INSERT INTO replica_groups (id, deployment_id, current_revision_id, state, state_changed_at, approved_replica_count) VALUES (@p1, @p2, @p3, 'ready', now(), @p4)`,
			pgx.NamedArgs{"p1": g.group, "p2": g.deployment, "p3": g.revision, "p4": approved})
	})
	return g
}

// observe adds n observed replicas without a session.
func (g sessionless) observe(n int) {
	g.e.T.Helper()
	g.e.Tx(func(tx pgx.Tx) {
		for range n {
			id := uuid.Must(uuid.NewV7())
			g.e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
				VALUES (@p1, @p2, @p3, @p4, 'terminating', now(), 'inactive', @p5)`,
				pgx.NamedArgs{"p1": id, "p2": g.deployment, "p3": g.group, "p4": g.revision, "p5": id.String()})
		}
	})
}

// check judges a number of replicas of the group and stores it when allowed.
func (g sessionless) check(approved, stored int32) string {
	g.e.T.Helper()
	var reason string
	err := pgx.BeginFunc(g.e.T.Context(), g.e.Pool, func(tx pgx.Tx) (err error) {
		reason, err = workersession.NewReplicaSessions().CheckReplicas(g.e.T.Context(), tx, deployment.ReplicaCheck{
			Group:         entity.NewID[deployment.ReplicaGroupKind](g.group),
			Owner:         entity.NewID[entity.UserKind](g.e.User),
			Project:       entity.NewID[entity.ProjectKind](g.e.Project),
			Domain:        entity.NewID[entity.DomainKind](g.e.Domain),
			ResourceGroup: entity.NewID[entity.ResourceGroupKind](g.e.GroupA),
			Target:        entity.NewFieldID[deploymententity.RevisionKind](g.revision),
			Approved:      approved, Stored: stored,
		})
		if err != nil || reason != "" {
			return err
		}
		_, err = tx.Exec(g.e.T.Context(), `UPDATE replica_groups SET approved_replica_count = $2 WHERE id = $1`, g.group, approved)
		return err
	})
	if err != nil {
		g.e.T.Fatal(err)
	}
	return reason
}

// cpuHeld is the cpu the replicas of the user hold.
func cpuHeld(e *sessiontest.Env) string {
	e.T.Helper()
	total, err := replicausage.New().Total(e.T.Context(), e.Pool, replicausage.Filter{Owner: uuid.NullUUID{UUID: e.User, Valid: true}})
	if err != nil {
		e.T.Fatal(err)
	}
	for _, s := range total.Slots {
		if s.Name == "cpu" {
			return s.Quantity.RatString()
		}
	}
	return "0"
}

func TestAReplicaNumberIsJudgedOnlyWhenItGrows(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	limitUserCPU(e, 3)
	g := addSessionless(e, 0, 1)
	if got := g.check(4, 0); got == "" {
		t.Fatal("4 replicas of 1 cpu are approved within 3 cpu")
	}
	if got := g.check(3, 0); got != "" {
		t.Fatalf("3 replicas: %s", got)
	}
	// The limit is reached: the same number and a lower one are not judged.
	if got := g.check(3, 3); got != "" {
		t.Errorf("the same number again: %s", got)
	}
	g.observe(3)
	if got := g.check(1, 3); got != "" {
		t.Errorf("a lower number: %s", got)
	}
	if got := cpuHeld(e); got != "3" {
		t.Errorf("cpu held while the replicas end = %s, want 3", got)
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE replicas SET state = 'terminated', terminated_at = now() WHERE replica_group_id = @p1`, pgx.NamedArgs{"p1": g.group})
	})
	if got := cpuHeld(e); got != "1" {
		t.Errorf("cpu held after the replicas ended = %s, want 1", got)
	}
}

func TestASessionIsPlacedAgainstWhatTheReplicasLeave(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	limitUserCPU(e, sessiontest.CPUPerSession+1)
	g := addSessionless(e, 0, 1)
	if got := g.check(2, 0); got != "" {
		t.Fatalf("2 replicas: %s", got)
	}
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	schedule(t, newStore(t, e), waiting)
	wantWait(t, e, waiting, session.WaitResourceLimit)
}

func TestAReplicaCountsAsAConcurrentSession(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	addSessionless(e, 1, 1)
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	s := newStore(t, e)
	candidates(t, s)
	wantWait(t, e, waiting, session.WaitSessionLimit)
}

func TestTwoDeploymentsGrowingAtOnceAreJudgedOneAfterAnother(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	limitUserCPU(e, 3)
	groups := []sessionless{addSessionless(e, 0, 1), addSessionless(e, 0, 1)}
	start := make(chan struct{})
	got := make(chan string, len(groups))
	for _, g := range groups {
		go func() {
			<-start
			got <- g.check(2, 0)
		}()
	}
	close(start)
	refused := 0
	for range groups {
		if <-got != "" {
			refused++
		}
	}
	if refused != 1 {
		t.Errorf("refused = %d, want 1", refused)
	}
}
