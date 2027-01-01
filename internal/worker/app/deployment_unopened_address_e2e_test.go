package app_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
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
	u := newUnopened(t, false, deployment.StrategyCanary, eagerCanary)
	u.unanswered(u.finished(u.target, u.old.group))
	u.wantWeight(100, "after the rollout")
	u.wantAddress(u.frontend, "pending", "", appaddress.ReasonNoExtAuthz)
}

func TestARollbackFinishesWithNoExtAuthzSettings(t *testing.T) {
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
	u := newUnopened(t, true, deployment.StrategyBlueGreen, `{"auto_promote": true}`)
	u.unanswered(u.finished(u.target, u.old.group))
	u.wantAddress(u.frontend, "pending", "", appaddress.ReasonNoRouteStatus)
}

func TestAnOpenedAddressPendingAgainHoldsTheRatio(t *testing.T) {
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
