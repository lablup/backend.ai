package workerdeployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	ingressrules "github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

const frontendIsPending = "pending"

// AddressCandidates returns at most limit deployments of state with a pending ingress frontend to
// write: not tried since it was pended, one whose cluster could not be asked (its backoff
// decides) or one tried Options.AddressRecheck ago.
func (s *Store) AddressCandidates(ctx context.Context, state deployment.State, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error) {
	sc := candidates(nil, deploymentUUIDs(in.Skip), in.Backoff, in.Limit)
	ids, err := s.q.AddressCandidates(ctx, s.pool, sqlgen.AddressCandidatesParams{
		FromState: string(state), Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim,
		RecheckSecs: s.addressRecheck.Seconds(), UnreachedReason: appaddress.ReasonUnreached})
	if err != nil {
		return nil, fmt.Errorf("find the addresses to write: %w", err)
	}
	return ids, nil
}

// PendingFrontends returns the pending ingress frontends of the deployment that are due, by the
// rule of AddressCandidates: one that waits for the recheck time is left alone, so that the write
// of another does not put that time off.
func (s *Store) PendingFrontends(ctx context.Context, id entity.DeploymentID) ([]ingressfrontend.FrontendID, error) {
	ids, err := s.q.PendingAddressFrontends(ctx, s.pool, sqlgen.PendingAddressFrontendsParams{
		DeploymentID: id.UUID(), RecheckSecs: s.addressRecheck.Seconds(), UnreachedReason: appaddress.ReasonUnreached})
	if err != nil {
		return nil, fmt.Errorf("read the pending frontends: %w", err)
	}
	return ids, nil
}

// AddressTarget reads what the frontend is written from, right before its write. ok is false when
// it is not pending any more.
func (s *Store) AddressTarget(ctx context.Context, id ingressfrontend.FrontendID) (appaddress.Target, bool, error) {
	read, err := s.readAddress(ctx, s.pool, id)
	if err != nil {
		return appaddress.Target{}, false, err
	}
	return read.target, read.state == frontendIsPending, nil
}

// addressRead is what was read of a frontend and its state, empty for a frontend that is gone or
// releasing.
type addressRead struct {
	target appaddress.Target
	state  string
}

func (s *Store) readAddress(ctx context.Context, db sqlgen.DBTX, id ingressfrontend.FrontendID) (addressRead, error) {
	var none addressRead
	t, ok, err := s.addresses.AddressSource(ctx, db, id.UUID())
	if err != nil || !ok {
		return none, err
	}
	backends, err := s.q.AddressBackends(ctx, db, t.TargetID)
	if err != nil {
		return none, fmt.Errorf("read the backends: %w", err)
	}
	groups, err := s.q.AddressGroups(ctx, db, t.TargetID)
	if err != nil {
		return none, fmt.Errorf("read the replica groups: %w", err)
	}
	target := appaddress.Target{
		Frontend: id, EnvironmentID: t.ExecutionEnvironmentID, Subdomain: t.Subdomain, Domain: t.Domain, Port: t.Port,
		Authenticated: t.Authenticated, HasIngressGateway: t.HasIngressGateway, GatewayNamespace: t.GatewayNamespace,
		GatewayName: t.GatewayName, ExtAuthzApplied: t.ExtAuthzApplied, Timeout: s.addressTimeout,
		Backend: entity.NewFieldID[ingressfrontend.BackendKind](t.BackendID),
	}
	if t.PreviousSubdomain != "" {
		target.Previous = &appaddress.PreviousTarget{
			Subdomain: t.PreviousSubdomain, Domain: t.PreviousDomain, Port: t.PreviousPort, Authenticated: t.PreviousAuthenticated,
			HasIngressGateway: t.PreviousHasIngressGateway, GatewayNamespace: t.PreviousGatewayNamespace,
			GatewayName: t.PreviousGatewayName, ExtAuthzApplied: t.PreviousExtAuthzApplied,
		}
	}
	for _, b := range backends {
		backend := appaddress.Backend{ID: b.ID}
		if b.Port.Valid {
			backend.Port = &b.Port.Int32
		}
		target.Backends = append(target.Backends, backend)
	}
	for _, g := range groups {
		target.Groups = append(target.Groups, appaddress.TargetGroup{ID: g.ID, Weight: g.TrafficWeight, Receiving: g.Receiving})
	}
	return addressRead{target: target, state: t.State}, nil
}

// RecordAddresses records what writing the frontends of a deployment of state gave. A frontend
// whose plan is no longer the one written is left pending, one another writer had applied too,
// so that it is written again. An applied one gives up its previous address, which is closed by
// then, with the name and port held for it. A cluster that could not be asked writes the failure row of the
// deployment. Once no frontend of the deployment is pending, the time the present ratio was applied
// is recorded. Once a rollout waits for none (HasWaitedFrontends), one under way is woken. A change of the URL the deployment shows wakes the
// deployment group Machine. While a deployment of the state, this one too, has a frontend not tried
// yet, it wakes the deployment Machine, so that the ones past the limit of a scan do not wait for
// the poll.
func (s *Store) RecordAddresses(ctx context.Context, state deployment.State, id entity.DeploymentID, writes []appaddress.Write) error {
	moved, more, waited := false, false, false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The deployment comes before its frontends, as in every write that pends them.
		if err := s.q.LockAddressDeployment(ctx, tx, id); err != nil {
			return fmt.Errorf("lock the deployment: %w", err)
		}
		frontends := make([]uuid.UUID, 0, len(writes))
		for _, w := range writes {
			frontends = append(frontends, w.Plan.Address.Frontend.UUID())
		}
		if err := s.claim.LockFrontends(ctx, tx, frontends); err != nil {
			return err
		}
		before, err := s.shownURL(ctx, tx, id)
		if err != nil {
			return err
		}
		unreached := ""
		for _, w := range writes {
			now, err := s.readAddress(ctx, tx, w.Plan.Address.Frontend)
			if err != nil {
				return err
			}
			if now.state == "" {
				continue
			}
			record := w.Record(now.target.Plan())
			err = s.claim.RecordAddress(ctx, tx, ingressclaim.AddressRecord{Frontend: w.Plan.Address.Frontend.UUID(),
				State: string(record.State), Reason: record.Reason, URL: record.URL})
			if err != nil {
				return err
			}
			if w.Unreached {
				unreached = w.Reason
			}
		}
		if err := s.claim.RecordTrafficApplied(ctx, tx, id.UUID()); err != nil {
			return err
		}
		key := phaseKey{string(state), deployment.PhaseWriteAddress}
		if unreached != "" {
			err := s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{
				failure(id.Runtime(), key, deployment.CodeAddressUnreached, unreached)}})
			if err != nil {
				return err
			}
		} else if err := s.recordCompletions(ctx, tx, []entity.RuntimeID{id.Runtime()}, key); err != nil {
			return err
		}
		waited, err = s.q.HasWaitedFrontends(ctx, tx, sqlgen.HasWaitedFrontendsParams{
			DeploymentID: id.UUID(), NoExtAuthzReason: appaddress.ReasonNoExtAuthz,
			NoRouteStatusReason: appaddress.ReasonNoRouteStatus, RecheckSecs: s.addressRecheck.Seconds()})
		if err != nil {
			return fmt.Errorf("find the frontends a rollout waits for: %w", err)
		}
		after, err := s.shownURL(ctx, tx, id)
		if err != nil {
			return err
		}
		moved = before != after
		more, err = s.q.HasUntriedAddresses(ctx, tx, string(state))
		if err != nil {
			return fmt.Errorf("find the addresses not tried: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if moved {
		s.notify(deploymentGroupType())
	}
	if more {
		s.notify(deploymentType())
	}
	// The next step of a rollout and the end of a dropped group wait for the frontends.
	if !waited && state != deployment.StateReady {
		s.notify(deploymentType(), groupType())
	}
	return nil
}

// shownURL returns the URL the deployment shows from its frontends, empty for none. The
// components that depend on the deployment wait for it.
func (s *Store) shownURL(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) (string, error) {
	all, err := s.addresses.Frontends(ctx, tx, deploymentUUIDs([]entity.DeploymentID{id}))
	if err != nil {
		return "", fmt.Errorf("read the URL of the deployment: %w", err)
	}
	publications := make([]ingressrules.Publication, 0, len(all[id.UUID()]))
	for _, f := range all[id.UUID()] {
		publications = append(publications, ingressrules.Publication{
			ID: entity.NewFieldID[ingressfrontend.Kind](f.ID), Port: f.Port, Position: f.Position,
			Public: f.Public, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
		})
	}
	if shown := ingressrules.PublicAddressOf(publications).URL; shown != nil {
		return *shown, nil
	}
	return "", nil
}
