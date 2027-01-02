package replicagroupmachine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// ApplyStore is the store of the apply Action (`store/worker/deployment`).
type ApplyStore interface {
	ApplyCandidates(ctx context.Context, from deployment.GroupState, in deployment.Scan[groupKind]) ([]deployment.ReplicaGroupID, error)
	PlanApplies(ctx context.Context, from deployment.GroupState, ids []deployment.ReplicaGroupID) (deployment.GroupApplies, error)
	RecordApplies(ctx context.Context, from deployment.GroupState, results []deployment.GroupApplyResult) ([]deployment.ReplicaGroupID, error)
}

// Runtime applies replica groups in execution environments;
// `environment.ReplicaGroupRouter` implements it.
type Runtime interface {
	Apply(ctx context.Context, env entity.ExecutionEnvironmentID, spec replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error)
	Scale(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID, scale replicagroup.Scale) (replicagroup.Reply, error)
}

// defaultCallTimeout is the default of Options.CallTimeout.
const defaultCallTimeout = 10 * time.Second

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
	timeout := cmp.Or(opts.CallTimeout, defaultCallTimeout)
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
// whose call failed (the store wrote its failure row) and Stale for any other.
func (a apply) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	plans, err := a.store.PlanApplies(ctx, a.from, ids)
	if err != nil {
		return nil, err
	}
	calls := make([]deployment.GroupApplyResult, 0, len(plans.Applies))
	failed := plans.Refused
	for _, p := range plans.Applies {
		res := a.call(ctx, p)
		if res.Code != "" {
			failed = append(failed, p.Spec.Group)
		}
		calls = append(calls, res)
	}
	var done []deployment.ReplicaGroupID
	if len(calls) > 0 {
		if done, err = a.store.RecordApplies(ctx, a.from, calls); err != nil {
			return nil, err
		}
	}
	out := results(rows, done, reconcile.Applied)
	retry := make(map[entity.RuntimeID]struct{}, len(failed))
	for _, id := range failed {
		retry[id.Runtime()] = struct{}{}
	}
	for i, r := range rows {
		if _, ok := retry[r.ID]; ok {
			out[i] = reconcile.Result{Kind: reconcile.Retry}
		}
	}
	return out, nil
}

// call applies the content of one group and then its number.
func (a apply) call(ctx context.Context, p deployment.GroupApply) deployment.GroupApplyResult {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	out := deployment.GroupApplyResult{Apply: p}
	reply, err := a.runtime.Apply(ctx, p.EnvironmentID, p.Spec)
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
		out.Code, out.Message = cmp.Or(reply.Code, deployment.CodeGroupRefused), cmp.Or(reply.Message, fmt.Sprintf("the replica group %s was refused", p.Spec.Group))
	}
	return out
}
