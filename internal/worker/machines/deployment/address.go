package deploymentmachine

import (
	"context"
	"log/slog"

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
	from    deployment.State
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
// rest of the rows, so it delays the others by one timeout.
//
// The result is Wait though the addresses are recorded: the loop leaves the target of an Action
// that returned Done or Applied out for the poll interval, and a pended frontend of it would wait.
func (a writeAddress) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	timedOut := map[entity.ExecutionEnvironmentID]bool{}
	out := make([]reconcile.Result, 0, len(rows))
	for _, id := range ids {
		kind, err := a.deployment(ctx, id, timedOut)
		if err != nil {
			return nil, err
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}

// deployment writes and records the pending frontends of one deployment. timedOut holds the
// environments whose request timed out, the zero id for the default one.
func (a writeAddress) deployment(ctx context.Context, id entity.DeploymentID, timedOut map[entity.ExecutionEnvironmentID]bool) (reconcile.ResultKind, error) {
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
		w := a.write(ctx, target.Plan(), timedOut)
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
func (a writeAddress) write(ctx context.Context, plan appaddress.Plan, timedOut map[entity.ExecutionEnvironmentID]bool) appaddress.Write {
	if plan.State != "" {
		return appaddress.Write{Plan: plan, State: plan.State, Reason: plan.Reason}
	}
	unreached := appaddress.Write{Plan: plan, State: appaddress.FrontendPending, Reason: appaddress.ReasonUnreached, Unreached: true}
	var env entity.ExecutionEnvironmentID
	if plan.EnvironmentID != nil {
		env = *plan.EnvironmentID
	}
	if timedOut[env] {
		return unreached
	}
	call, cancel := context.WithTimeout(ctx, plan.Timeout)
	defer cancel()
	address := plan.Address
	if plan.Authenticated {
		address.AllowedOrigins = a.origins
	}
	reply, err := a.addresses.ApplyAppAddress(call, plan.EnvironmentID, address)
	var status appaddress.Status
	if err == nil && !reply.Rejected {
		status, err = a.addresses.ObserveAppAddress(call, plan.EnvironmentID, address.Frontend)
	}
	frontend := address.Frontend
	switch {
	case err != nil:
		timedOut[env] = call.Err() != nil
		slog.WarnContext(ctx, "write the address of the app failed", "ingress_frontend", frontend, "error", err)
		return unreached
	case reply.Rejected:
		slog.WarnContext(ctx, "the cluster refused the address of the app", "ingress_frontend", frontend,
			"code", reply.Code, "message", reply.Message)
		return appaddress.Write{Plan: plan, State: appaddress.FrontendFailed, Reason: reasonRefused + reply.Code}
	case status.State == appaddress.StateApplied:
		return appaddress.Write{Plan: plan, State: appaddress.FrontendApplied}
	case status.State == appaddress.StateRefused:
		return appaddress.Write{Plan: plan, State: appaddress.FrontendFailed, Reason: reasonRefused + status.Reason}
	}
	return appaddress.Write{Plan: plan, State: appaddress.FrontendPending, Reason: status.Reason}
}
