package replicagroupmachine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// ApplyStore is the store of the apply Action (`store/worker/deployment`).
type ApplyStore interface {
	ApplyCandidates(ctx context.Context, from deployment.GroupState, in deployment.Scan[groupKind]) ([]deployment.ReplicaGroupID, error)
	PlanApplies(ctx context.Context, from deployment.GroupState, ids []deployment.ReplicaGroupID, leftOut []entity.ExecutionEnvironmentID) (deployment.GroupApplies, error)
	// Withdrawable reports whether the group of apply may still be deleted.
	Withdrawable(ctx context.Context, apply deployment.GroupApply) (bool, error)
	RecordApplies(ctx context.Context, from deployment.GroupState, results []deployment.GroupApplyResult) ([]deployment.ReplicaGroupID, error)
}

// Runtime applies replica groups in execution environments;
// `environment.ReplicaGroupRouter` implements it.
type Runtime interface {
	Apply(ctx context.Context, env entity.ExecutionEnvironmentID, spec replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error)
	Scale(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID, scale replicagroup.Scale) (replicagroup.Reply, error)
	Delete(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID) error
}

// DefaultCallTimeout is the default of Options.CallTimeout.
const DefaultCallTimeout = 10 * time.Second

// Options tunes the apply Action.
type Options struct {
	// CallTimeout limits the calls of one replica group. Zero means 10s.
	CallTimeout time.Duration
}

// RunEnvironments adds the apply Actions: a deploying or ready group an environment runs gets
// its content and its number applied there.
func (m *Machine) RunEnvironments(store ApplyStore, runtime Runtime, opts Options) error {
	switch {
	case store == nil || runtime == nil:
		return errors.New("replica group machine: the apply store and the runtime are required")
	case opts.CallTimeout < 0:
		return errors.New("replica group machine: the call timeout is negative")
	}
	timeout := cmp.Or(opts.CallTimeout, DefaultCallTimeout)
	for _, from := range []deployment.GroupState{deployment.GroupDeploying, deployment.GroupReady} {
		m.actions = append(m.actions, apply{store: store, runtime: runtime, from: from, timeout: timeout})
	}
	return nil
}

// apply applies the replica groups of one state to their environments. The calls are made
// outside a transaction.
type apply struct {
	store   ApplyStore
	runtime Runtime
	from    deployment.GroupState
	timeout time.Duration
}

func (apply) Phase() string { return deployment.PhaseApply }

func (a apply) State() deployment.GroupState { return a.from }

func (a apply) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.ApplyCandidates(ctx, a.from, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a group its environment accepted, Retry for one that was refused or
// whose call failed (the store wrote its failure row) and Stale for any other. It plans, calls
// and records one group at a time, so that the time a mark keeps for a call is the time right
// before it. An error of one group does not stop the others; it fails the batch after them, and
// the loop applies its halves again, where a group recorded already is not due. Once a call to an
// environment runs out of time, its other groups of the batch are not called and return Wait.
func (a apply) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	out := results(rows, nil, reconcile.Applied)
	var failed error
	stalled := map[entity.ExecutionEnvironmentID]bool{}
	for i, id := range ids {
		kind, err := a.one(ctx, id, stalled)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("apply the replica group %s: %w", id, err))
			continue
		}
		out[i] = reconcile.Result{Kind: kind}
	}
	if failed != nil {
		return nil, failed
	}
	return out, nil
}

// one applies one group, and adds its environment to stalled when a call to it ran out of time.
func (a apply) one(ctx context.Context, id deployment.ReplicaGroupID, stalled map[entity.ExecutionEnvironmentID]bool) (reconcile.ResultKind, error) {
	var none reconcile.ResultKind
	plans, err := a.store.PlanApplies(ctx, a.from, []deployment.ReplicaGroupID{id}, slices.Collect(maps.Keys(stalled)))
	if err != nil {
		return none, err
	}
	refused := len(plans.Refused) > 0
	switch {
	case len(plans.Applies) > 0:
	case refused:
		return reconcile.Retry, nil
	case len(plans.Held) > 0:
		return reconcile.Wait, nil
	default:
		return reconcile.Stale, nil
	}
	call, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	res := a.call(call, plans.Applies[0])
	if res.Code == deployment.CodeGroupUnreached && call.Err() != nil {
		stalled[plans.Applies[0].EnvironmentID] = true
	}
	done, err := a.store.RecordApplies(ctx, a.from, []deployment.GroupApplyResult{res})
	switch {
	case err != nil:
		return none, err
	case res.Code != "" || refused:
		return reconcile.Retry, nil
	case len(done) == 0:
		return reconcile.Stale, nil
	}
	return reconcile.Applied, nil
}

// call applies the content of one group and then its number, the number alone when the content
// is held back.
func (a apply) call(ctx context.Context, p deployment.GroupApply) deployment.GroupApplyResult {
	out := deployment.GroupApplyResult{Apply: p}
	var reply replicagroup.Reply
	var err error
	if !p.NumberOnly {
		reply, err = a.runtime.Apply(ctx, p.EnvironmentID, p.Spec)
	}
	if err == nil && !reply.Rejected {
		scale := replicagroup.Scale{Fixed: &replicagroup.FixedScale{Replicas: p.Applied.Replicas}}
		reply, err = a.runtime.Scale(ctx, p.EnvironmentID, p.Spec.Group, scale)
	}
	switch {
	case err != nil:
		// The error of a call is not kept: it may quote what was sent, secrets included.
		slog.WarnContext(ctx, "apply the replica group failed", "replica_group", p.Spec.Group, "execution_environment", p.EnvironmentID)
		out.Code, out.Message = deployment.CodeGroupUnreached, "the execution environment could not be reached"
	case reply.Rejected:
		slog.WarnContext(ctx, "the execution environment refused the replica group", "replica_group", p.Spec.Group, "execution_environment", p.EnvironmentID, "code", reply.Code)
		out.Code, out.Message = cmp.Or(reply.Code, deployment.CodeGroupRejected), cmp.Or(reply.Message, fmt.Sprintf("the replica group %s was refused", p.Spec.Group))
		out.Withdrawn = a.withdraw(ctx, p)
	}
	return out
}

// withdraw deletes what a rejected group of sessions may have left in its environment, and
// reports whether its mark can go.
func (a apply) withdraw(ctx context.Context, p deployment.GroupApply) bool {
	if !p.Withdrawable {
		return false
	}
	if ok, err := a.store.Withdrawable(ctx, p); err != nil || !ok {
		return false
	}
	if err := a.runtime.Delete(ctx, p.EnvironmentID, p.Spec.Group); err != nil {
		slog.WarnContext(ctx, "delete the rejected replica group failed", "replica_group", p.Spec.Group, "execution_environment", p.EnvironmentID)
		return false
	}
	return true
}
