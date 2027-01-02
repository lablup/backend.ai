package app_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

const eagerCanary = `{"step_weight": 25, "step_interval_seconds": 0}`

// unopened is a rollout whose ingress frontend was never applied.
type unopened struct {
	*rollout
	ingressGateway uuid.UUID
}

// newUnopened starts a rollout with a frontend the cluster cannot open: one of authenticated use
// with no ext_authz settings, or with silent one whose route gets no status. It returns once the
// target replica group is ready and the frontend was written for that.
func newUnopened(t *testing.T, silent bool, strategy, settings string) *unopened {
	t.Helper()
	a := newAddressed(t)
	purpose, reason := "authenticated", appaddress.ReasonNoExtAuthz
	if silent {
		a.silent, a.accept = true, false
		purpose, reason = "public", appaddress.ReasonNoRouteStatus
	}
	r := &rollout{addressed: a, old: a.newDeployed(strategy, settings, 2)}
	a.dep = r.old.id
	r.frontend, r.group = a.publish(purpose, "o"+tail()+".example.com")
	u := &unopened{rollout: r, ingressGateway: a.ingressGateway(r.group)}
	a.pass()
	a.wantAddress(r.frontend, "pending", "", reason)
	a.activate(a.dep, 2, strategy, settings)
	a.settle(true, func() bool {
		tg := a.targetGroup(a.dep)
		return tg != uuid.Nil && a.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) == "ready"
	})
	r.target = a.targetGroup(a.dep)
	a.pass()
	a.wantAddress(r.frontend, "pending", "", reason)
	return u
}

// recheck moves the last change of the state and the last write of the frontend past the recheck
// time and writes it again.
func (r *rollout) recheck() {
	r.exec(`UPDATE ingress_frontends SET changed_at = now() - interval '2 hours' WHERE id = $1`, r.frontend)
	r.due(r.frontend)
	r.pass()
}

// unanswered runs the rollout while the address stays pending, each write of it repeated past the
// recheck time, until done holds.
func (r *rollout) unanswered(done func() bool) {
	r.t.Helper()
	for range 60 {
		r.round(true)
		r.pass()
		r.recheck()
		if done() {
			return
		}
	}
	r.t.Fatalf("the rollout did not finish: state %s, weight of the target group %d", r.depState(r.dep), r.weight(r.target))
}

// finished reports whether the deployment is ready on the group and the other is terminated.
func (r *rollout) finished(serving, dropped uuid.UUID) func() bool {
	return func() bool {
		return r.depState(r.dep) == "ready" && r.terminated(dropped)() &&
			r.text(`SELECT primary_replica_group_id::text FROM deployments WHERE id = $1`, r.dep) == serving.String()
	}
}

func TestACanaryFinishesWithNoExtAuthzSettings(t *testing.T) {
	t.Parallel()
	u := newUnopened(t, false, deployment.StrategyCanary, eagerCanary)
	u.unanswered(u.finished(u.target, u.old.group))
	u.wantWeight(100, "after the rollout")
	u.wantAddress(u.frontend, "pending", "", appaddress.ReasonNoExtAuthz)
}

func TestARollbackFinishesWithNoExtAuthzSettings(t *testing.T) {
	t.Parallel()
	u := newUnopened(t, false, deployment.StrategyCanary, hourlyCanary)
	u.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '3 hours' WHERE id = $1`, u.target)
	u.recheck()
	u.round(true)
	u.wantWeight(25, "after the first interval")

	u.exec(`UPDATE deployments SET deploying_timeout_seconds = 1, state_changed_at = now() - interval '1 hour' WHERE id = $1`, u.dep)
	u.unanswered(u.finished(u.old.group, u.target))
	if w := u.weight(u.old.group); w != 100 {
		t.Fatalf("weight of the previous group = %d, want 100", w)
	}
	u.wantAddress(u.frontend, "pending", "", appaddress.ReasonNoExtAuthz)
}

func TestARolloutFinishesWithNoStatusOfTheRoute(t *testing.T) {
	t.Parallel()
	u := newUnopened(t, true, deployment.StrategyBlueGreen, `{"auto_promote": true}`)
	u.unanswered(u.finished(u.target, u.old.group))
	u.wantAddress(u.frontend, "pending", "", appaddress.ReasonNoRouteStatus)
}

func TestAPendOfAnUnopenedAddressDoesNotRestartTheStepInterval(t *testing.T) {
	t.Parallel()
	u := newUnopened(t, false, deployment.StrategyCanary, hourlyCanary)
	u.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '3 hours' WHERE id = $1`, u.target)
	u.recheck()
	u.round(true)
	u.wantWeight(25, "after the first interval")
	u.pass()

	// Pended a minute ago, as a replica that starts to run does, and written again past the
	// recheck time.
	pendedAgain := func() {
		u.exec(`UPDATE ingress_frontends SET state = 'pending', failure_reason = $2, changed_at = now() - interval '1 minute',
			updated_at = now() WHERE id = $1`, u.frontend, appaddress.ReasonNoExtAuthz)
	}
	u.ago("30 minutes", "30 minutes")
	pendedAgain()
	u.round(true)
	u.wantWeight(25, "within the interval from the write of the ratio")

	u.ago("2 hours", "2 hours")
	pendedAgain()
	u.round(true)
	u.wantWeight(50, "after the interval from the write of the ratio")
	if got := u.appliedAt(); got != "" {
		t.Fatalf("applied time of the ratio = %s, want none", got)
	}
}

func TestARecordPastTheRecheckTimeWakesTheRollout(t *testing.T) {
	t.Parallel()
	u := newUnopened(t, false, deployment.StrategyCanary, hourlyCanary)
	notes := make(chan worker.Notification, 64)
	u.forward(notes)
	u.drain(notes)
	group := deployment.ReplicaGroupKind{}.Type()

	u.pend(u.frontend)
	u.exec(`UPDATE ingress_frontends SET changed_at = now() WHERE id = $1`, u.frontend)
	writtenAt := u.text(`SELECT updated_at::text FROM ingress_frontends WHERE id = $1`, u.frontend)
	u.pass()
	if u.text(`SELECT updated_at::text FROM ingress_frontends WHERE id = $1`, u.frontend) == writtenAt {
		t.Fatal("the address was not written before the recheck time")
	}
	if got := u.drain(notes); slices.Contains(got, group) {
		t.Fatalf("wake-ups before the recheck time = %v, want none of the replica groups", got)
	}

	u.recheck()
	got := u.drain(notes)
	for _, want := range []entity.Type{deployment.Type(), group} {
		if !slices.Contains(got, want) {
			t.Fatalf("wake-ups past the recheck time = %v, want %s", got, want)
		}
	}
}

func TestAnOpenedAddressPendingAgainHoldsTheRatio(t *testing.T) {
	t.Parallel()
	r := newRollout(t, deployment.StrategyCanary, hourlyCanary)
	url := r.text(`SELECT url FROM ingress_frontends WHERE id = $1`, r.frontend)
	r.silent, r.accept = true, false
	r.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '3 hours' WHERE id = $1`, r.target)
	r.pass()
	r.wantWeight(25, "after the first interval")

	// The step interval has passed too, so the frontend alone holds the ratio.
	r.ago("3 hours", "3 hours")
	r.recheck()
	r.round(true)
	r.pass()
	r.wantWeight(25, "with the opened address pending past the recheck time")
	r.wantAddress(r.frontend, "pending", url, appaddress.ReasonNoRouteStatus)

	r.silent = false
	r.answer()
	r.wantState(r.frontend, "applied")
	r.ago("3 hours", "2 hours")
	r.round(true)
	r.wantWeight(50, "after the address is applied")
}

func TestARolloutWaitsForAnAddressThatMayStillOpen(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		// reason of the frontend, empty for one not tried.
		reason string
		// age is how long the frontend has been pending at its last write.
		age string
	}{
		{"not tried", "", "2 hours"},
		{"no ext_authz settings before the recheck time", appaddress.ReasonNoExtAuthz, "10 seconds"},
		{"no status of the route before the recheck time", appaddress.ReasonNoRouteStatus, "10 seconds"},
		{"cluster not reached", appaddress.ReasonUnreached, "2 hours"},
		{"not accepted yet", "not accepted yet", "2 hours"},
	}
	u := newUnopened(t, false, deployment.StrategyCanary, hourlyCanary)
	u.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '3 hours' WHERE id = $1`, u.target)
	for _, c := range cases {
		u.exec(`UPDATE ingress_frontends SET failure_reason = NULLIF($2, ''), changed_at = now() - $3::interval, updated_at = now()
			WHERE id = $1`, u.frontend, c.reason, c.age)
		u.round(true)
		if w := u.weight(u.target); w != 0 {
			t.Fatalf("%s: weight of the target group = %d, want 0", c.name, w)
		}
	}

	// The frontend alone held the ratio.
	u.applied(u.frontend)
	u.round(true)
	u.wantWeight(25, "with the frontend applied")
}

func TestAWaitingAddressOpensWithThePresentRatio(t *testing.T) {
	t.Parallel()
	u := newUnopened(t, false, deployment.StrategyCanary, eagerCanary)
	u.unanswered(u.finished(u.target, u.old.group))
	if _, ok := u.written(u.frontend); ok {
		t.Fatal("the route is written with no ext_authz settings")
	}

	u.extAuthz(u.ingressGateway, "applied")
	u.due(u.frontend)
	u.pass()
	name := u.text(`SELECT subdomain FROM ingress_frontends WHERE id = $1`, u.frontend)
	domain := u.text(`SELECT wildcard_domain FROM ingress_gateway_groups WHERE id = $1`, u.group)
	u.wantAddress(u.frontend, "applied", "https://"+name+"."+domain, "")
	if got := u.weights(u.frontend); slices.Max(got) != 100 {
		t.Fatalf("weights = %v, want the whole traffic on one group", got)
	}
	address, _ := u.written(u.frontend)
	for _, g := range address.Groups {
		if (g.Weight == 100) != (g.ID == u.target) {
			t.Fatalf("groups = %+v, want the traffic on %s", address.Groups, u.target)
		}
	}
}

func TestAnUnsyncedEnvironmentLeavesAnUnopenedAddressAsItIs(t *testing.T) {
	t.Parallel()
	u := newUnopened(t, true, deployment.StrategyCanary, hourlyCanary)
	u.exec(`UPDATE ingress_frontends SET changed_at = now() - interval '2 hours' WHERE id = $1`, u.frontend)
	u.due(u.frontend)
	row := func() string {
		return u.text(`SELECT concat_ws('|', state, failure_reason, changed_at, updated_at) FROM ingress_frontends WHERE id = $1`, u.frontend)
	}
	failures := func() string {
		return u.text(`SELECT coalesce(sum(attempts), 0)::text FROM transition_history WHERE target_id = $1 AND result = 'failure'`, u.dep)
	}
	before, failed, writes := row(), failures(), u.calls(u.frontend)

	u.env.SetSynced(false)
	u.pass()
	if u.calls(u.frontend) == writes {
		t.Fatal("the address was not written")
	}
	if got := row(); got != before {
		t.Fatalf("frontend = %q, want %q", got, before)
	}
	if got := failures(); got != failed {
		t.Fatalf("failed attempts = %s, want %s", got, failed)
	}
	u.wantWeight(0, "before the step interval")

	// The step interval passes, so the rollout moves on and pends the frontend.
	u.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '3 hours' WHERE id = $1`, u.target)
	u.round(true)
	u.wantWeight(25, "with the environment not synced")
	u.pass()
	u.wantAddress(u.frontend, "pending", "", "")

	u.env.SetSynced(true)
	u.pass()
	u.wantAddress(u.frontend, "pending", "", appaddress.ReasonNoRouteStatus)
	u.silent = false
	u.answer()
	u.wantState(u.frontend, "applied")
}
