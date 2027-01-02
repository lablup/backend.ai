package environment

import (
	"context"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// ReplicaEnvironments returns the built environments and those of them that place their
// replicas, each in order, from one view of the registry, and false before the registered
// environments were read once.
func (r *Registry) ReplicaEnvironments() (executionenvironment.ReplicaEnvironments, bool) {
	if !r.loaded.Load() {
		return executionenvironment.ReplicaEnvironments{}, false
	}
	out := executionenvironment.ReplicaEnvironments{Placing: []entity.ExecutionEnvironmentID{}, Built: []entity.ExecutionEnvironmentID{}}
	for id, e := range r.snapshot() {
		if !e.built() {
			continue
		}
		out.Built = append(out.Built, id)
		if e.env.Capabilities().PlacesReplicas {
			out.Placing = append(out.Placing, id)
		}
	}
	sortIDs(out.Placing)
	sortIDs(out.Built)
	return out, true
}

// ReplicaGroupRouter is the replica group Runtime of the worker: it sends each call to the
// runtime of the environment the call names. An environment that is not registered or not built is
// an error to retry, and so is an Observe of one whose watch on this server is not synced: the
// other calls do not need the cache. Build it with NewReplicaGroupRouter.
type ReplicaGroupRouter struct {
	reg *Registry
}

// NewReplicaGroupRouter returns the router on reg.
func NewReplicaGroupRouter(reg *Registry) *ReplicaGroupRouter { return &ReplicaGroupRouter{reg: reg} }

func (g *ReplicaGroupRouter) on(ctx context.Context, env entity.ExecutionEnvironmentID, call func(ReplicaGroupRuntime) error) error {
	e, err := g.reg.target(&env)
	if err != nil {
		return err
	}
	return e.do(ctx, func() error { return call(e.env.ReplicaGroups()) })
}

// Apply applies the content of a group in the environment env.
func (g *ReplicaGroupRouter) Apply(ctx context.Context, env entity.ExecutionEnvironmentID, spec replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error) {
	var reply replicagroup.Reply
	err := g.on(ctx, env, func(r ReplicaGroupRuntime) error {
		var callErr error
		reply, callErr = r.Apply(ctx, spec)
		return callErr
	})
	return reply, err
}

// Scale sets the number of replicas of a group in the environment env.
func (g *ReplicaGroupRouter) Scale(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID, scale replicagroup.Scale) (replicagroup.Reply, error) {
	var reply replicagroup.Reply
	err := g.on(ctx, env, func(r ReplicaGroupRuntime) error {
		var callErr error
		reply, callErr = r.Scale(ctx, group, scale)
		return callErr
	})
	return reply, err
}

// Delete deletes the group in the environment env.
func (g *ReplicaGroupRouter) Delete(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID) error {
	return g.on(ctx, env, func(r ReplicaGroupRuntime) error { return r.Delete(ctx, group) })
}

// Observe returns the reports of the groups in the environment env.
func (g *ReplicaGroupRouter) Observe(ctx context.Context, env entity.ExecutionEnvironmentID, groups []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error) {
	e, err := g.reg.target(&env)
	if err != nil {
		return nil, err
	}
	if !synced(e.env) {
		return nil, fmt.Errorf("the execution environment %s is not synced yet", env)
	}
	var reports []replicagroup.ReplicaGroupReport
	err = g.on(ctx, env, func(r ReplicaGroupRuntime) error {
		var callErr error
		reports, callErr = r.Observe(ctx, groups)
		return callErr
	})
	return reports, err
}

// ConfirmAbsentReplicas returns the replicas of ids the group does not have in the environment env.
func (g *ReplicaGroupRouter) ConfirmAbsentReplicas(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID, ids []string) ([]string, error) {
	ctx, cancel := g.reg.confirming(ctx)
	defer cancel()
	var absent []string
	err := g.on(ctx, env, func(r ReplicaGroupRuntime) error {
		var callErr error
		absent, callErr = r.ConfirmAbsentReplicas(ctx, group, ids)
		return callErr
	})
	return absent, err
}

// ConfirmAbsentGroup reports whether the environment env has nothing of the group.
func (g *ReplicaGroupRouter) ConfirmAbsentGroup(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID) (bool, error) {
	ctx, cancel := g.reg.confirming(ctx)
	defer cancel()
	var absent bool
	err := g.on(ctx, env, func(r ReplicaGroupRuntime) error {
		var callErr error
		absent, callErr = r.ConfirmAbsentGroup(ctx, group)
		return callErr
	})
	return absent, err
}
