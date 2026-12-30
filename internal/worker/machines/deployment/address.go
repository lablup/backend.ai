package deploymentmachine

import (
	"context"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Addresses writes the addresses of apps in the clusters; `environment.AppAddressRouter`
// implements it. A nil environment is the default one.
type Addresses interface {
	ApplyAppAddress(ctx context.Context, env *entity.ExecutionEnvironmentID, address appaddress.Address) (appaddress.Reply, error)
	ObserveAppAddress(ctx context.Context, env *entity.ExecutionEnvironmentID, frontend ingressfrontend.FrontendID) (appaddress.Status, error)
	DeleteAppPreviousRoute(ctx context.Context, env *entity.ExecutionEnvironmentID, frontend ingressfrontend.FrontendID) error
}

// The reasons of a write of an address. An error of a cluster may hold its address, so its text
// goes to the log alone.
const (
	reasonRefused = "the cluster refused the address: "
)

// writeAddress writes the pending ingress frontends of the deployments of one state.
type writeAddress struct {
	store     Store
	addresses Addresses
	// origins are the origins of the WebUI, which the addresses of authenticated use allow.
	origins []string
	reread  rereads
	from    deployment.State
}

// rereads is how a written address the cluster has not answered for is read again: after a wait,
// then after twice that, and so on while the waits add up to total at most.
type rereads struct {
	after time.Duration
	total time.Duration
}

// batch is what the writes of one Apply learned of the environments, the zero id for the default
// one: the ones whose request timed out, which are not asked again, and the ones that did not
// answer for a route in the whole time of the rereads, whose next routes are read once.
type batch struct {
	timedOut  map[entity.ExecutionEnvironmentID]bool
	unsettled map[entity.ExecutionEnvironmentID]bool
}

func (writeAddress) Phase() string { return deployment.PhaseWriteAddress }

func (a writeAddress) State() deployment.State { return a.from }

func (a writeAddress) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.AddressCandidates(ctx, a.from, in)
	return runtimeIDs(ids), err
}

// Apply returns Retry for a deployment whose cluster could not be asked (its failure row is
// written), Stale for one with no pending frontend and Wait for any other, one the cluster has
// not answered for too: Wait does not keep the deployment out of Candidates for the poll
// interval, so a later change is written at the next wake-up. A write of the same values again
// only reads the cluster. An environment whose request timed out is not asked again for the
// rest of the rows, so it delays the others by one timeout. A written address the cluster has not
// answered for is read again within the Apply, so that it is recorded applied without waiting for
// the recheck time of the store and a later poll; an environment that did not answer in that time
// delays the others by it once.
//
// The result is Wait though the addresses are recorded: the loop leaves the target of an Action
// that returned Done or Applied out for the poll interval, and a pended frontend of it would wait.
func (a writeAddress) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	b := batch{timedOut: map[entity.ExecutionEnvironmentID]bool{}, unsettled: map[entity.ExecutionEnvironmentID]bool{}}
	out := make([]reconcile.Result, 0, len(rows))
	for _, id := range ids {
		kind, err := a.deployment(ctx, id, b)
		if err != nil {
			return nil, err
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}

// deployment writes and records the pending frontends of one deployment.
func (a writeAddress) deployment(ctx context.Context, id entity.DeploymentID, b batch) (reconcile.ResultKind, error) {
	frontends, err := a.store.PendingFrontends(ctx, id)
	if err != nil {
		return "", err
	}
	writes := make([]appaddress.Write, 0, len(frontends))
	unreached := false
	for _, frontend := range frontends {
		target, ok, err := a.store.AddressTarget(ctx, frontend)
		if err != nil {
			return "", err
		}
		if !ok {
			continue
		}
		w := a.write(ctx, target.Plan(), b)
		unreached = unreached || w.Unreached
		writes = append(writes, w)
	}
	if len(writes) == 0 {
		return reconcile.Stale, nil
	}
	if err := a.store.RecordAddresses(ctx, a.from, id, writes); err != nil {
		return "", err
	}
	if unreached {
		return reconcile.Retry, nil
	}
	return reconcile.Wait, nil
}

// write writes one address and returns what the cluster says of it.
//
// The previous address goes to its own route first: writing the new one closes it on the route of
// the frontend, so nothing is written there when that fails. While the new one cannot be written,
// the route of the frontend takes the previous one too, so that it has the ratio of now. The route
// of the previous address is deleted once the new one is applied, also one a move back left.
func (a writeAddress) write(ctx context.Context, plan appaddress.Plan, b batch) appaddress.Write {
	left := appaddress.Write{Plan: plan, State: plan.State, Reason: plan.Reason}
	if plan.State != "" && plan.Previous == nil {
		return left
	}
	unreached := appaddress.Write{Plan: plan, State: appaddress.FrontendPending, Reason: appaddress.ReasonUnreached, Unreached: true}
	var env entity.ExecutionEnvironmentID
	if plan.EnvironmentID != nil {
		env = *plan.EnvironmentID
	}
	if b.timedOut[env] {
		return unreached
	}
	call, cancel := context.WithTimeout(ctx, plan.Timeout)
	defer cancel()
	failed := func(err error) appaddress.Write {
		b.timedOut[env] = call.Err() != nil
		slog.WarnContext(ctx, "write the address of the app failed", "ingress_frontend", plan.Address.Frontend, "error", err)
		return unreached
	}
	var previous appaddress.Address
	if plan.Previous != nil {
		previous = a.withOrigins(*plan.Previous, plan.PreviousAuthenticated)
		reply, err := a.apply(call, plan.EnvironmentID, previous)
		switch {
		case err != nil:
			return failed(err)
		case reply.Rejected && plan.State == "":
			return appaddress.Write{Plan: plan, State: appaddress.FrontendFailed, Reason: reasonRefused + reply.Code}
		case reply.Rejected:
			return left
		}
		previous.Previous = false
		if plan.State != "" {
			if _, err := a.apply(call, plan.EnvironmentID, previous); err != nil {
				return failed(err)
			}
			return left
		}
	}
	address := a.withOrigins(plan.Address, plan.Authenticated)
	reply, err := a.apply(call, plan.EnvironmentID, address)
	if err != nil {
		return failed(err)
	}
	if reply.Rejected {
		if plan.Previous != nil {
			if _, err := a.apply(call, plan.EnvironmentID, previous); err != nil {
				return failed(err)
			}
		}
		return appaddress.Write{Plan: plan, State: appaddress.FrontendFailed, Reason: reasonRefused + reply.Code}
	}
	status, err := a.addresses.ObserveAppAddress(call, plan.EnvironmentID, address.Frontend)
	if err == nil && status.State == appaddress.StatePending && !b.unsettled[env] {
		status = a.settle(call, plan.EnvironmentID, address.Frontend, status)
		b.unsettled[env] = status.State == appaddress.StatePending
	}
	switch {
	case err != nil:
		return failed(err)
	case status.State == appaddress.StateApplied:
		if err := a.addresses.DeleteAppPreviousRoute(call, plan.EnvironmentID, address.Frontend); err != nil {
			return failed(err)
		}
		return appaddress.Write{Plan: plan, State: appaddress.FrontendApplied}
	case status.State == appaddress.StateRefused:
		return appaddress.Write{Plan: plan, State: appaddress.FrontendFailed, Reason: reasonRefused + status.Reason}
	}
	return appaddress.Write{Plan: plan, State: appaddress.FrontendPending, Reason: status.Reason}
}

// settle reads a written address again while the cluster has not answered for it and returns the
// last status read. A read that fails, or the end of the time of the write, ends it.
func (a writeAddress) settle(ctx context.Context, env *entity.ExecutionEnvironmentID, frontend ingressfrontend.FrontendID, last appaddress.Status) appaddress.Status {
	for wait, waited := a.reread.after, time.Duration(0); waited+wait <= a.reread.total; wait *= 2 {
		select {
		case <-ctx.Done():
			return last
		case <-time.After(wait):
		}
		waited += wait
		status, err := a.addresses.ObserveAppAddress(ctx, env, frontend)
		if err != nil {
			return last
		}
		if last = status; status.State != appaddress.StatePending {
			break
		}
	}
	return last
}

// withOrigins adds the origins of the WebUI to an address of authenticated use.
func (a writeAddress) withOrigins(address appaddress.Address, authenticated bool) appaddress.Address {
	if authenticated {
		address.AllowedOrigins = a.origins
	}
	return address
}

// apply writes the address and logs a rejection.
func (a writeAddress) apply(ctx context.Context, env *entity.ExecutionEnvironmentID, address appaddress.Address) (appaddress.Reply, error) {
	reply, err := a.addresses.ApplyAppAddress(ctx, env, address)
	if err == nil && reply.Rejected {
		slog.WarnContext(ctx, "the cluster refused the address of the app", "ingress_frontend", address.Frontend,
			"previous", address.Previous, "code", reply.Code, "message", reply.Message)
	}
	return reply, err
}
