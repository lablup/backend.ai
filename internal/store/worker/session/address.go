package workersession

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// The kinds of the runtime objects registered before an app address of a session is written: the
// HTTPRoutes of a frontend, targeting the frontend, and the Service of a session, targeting the
// session.
const (
	appRouteKind          = "app_route"
	sessionAppServiceKind = "session_app_service"
)

const frontendIsPending = "pending"

// AddressCandidates returns at most a.Limit sessions of a.State whose main kernel runs with a
// pending ingress frontend of an HTTP app to write: not tried since it was pended, one whose
// cluster could not be asked (the backoff decides) or one tried Options.AddressRecheck ago.
func (s *Store) AddressCandidates(ctx context.Context, a session.ActionScan) ([]entity.SessionID, error) {
	ids, err := s.q.AddressCandidates(ctx, s.pool, sqlgen.AddressCandidatesParams{
		FromState: string(a.State), Skip: sessionUUIDs(a.Skip), Phase: phaseOf(a.Phase), BaseSeconds: a.Base.Seconds(),
		MaxSeconds: a.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(a.Limit),
		RecheckSecs: s.addressRecheck.Seconds(), UnreachedReason: appaddress.ReasonUnreached})
	if err != nil {
		return nil, fmt.Errorf("find the addresses to write: %w", err)
	}
	return ids, nil
}

// PendingFrontends returns the pending frontends of the session that are due, by the rule of
// AddressCandidates.
func (s *Store) PendingFrontends(ctx context.Context, id entity.SessionID) ([]ingressfrontend.FrontendID, error) {
	ids, err := s.q.PendingAddressFrontends(ctx, s.pool, sqlgen.PendingAddressFrontendsParams{
		SessionID: id.UUID(), RecheckSecs: s.addressRecheck.Seconds(), UnreachedReason: appaddress.ReasonUnreached})
	if err != nil {
		return nil, fmt.Errorf("read the pending frontends: %w", err)
	}
	return ids, nil
}

// AddressTarget reads what the frontend of the session is written from, right before its write,
// and registers the objects of the write in the same transaction, so that none is made without its
// registration. ok is false, with nothing registered, when the frontend is not pending any more or
// is being released, or the session ended or has no running main kernel.
func (s *Store) AddressTarget(ctx context.Context, id entity.SessionID, frontend ingressfrontend.FrontendID) (appaddress.Target, bool, error) {
	var target appaddress.Target
	ok := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		states, err := s.lockAddress(ctx, tx, id, []uuid.UUID{frontend.UUID()})
		if err != nil || len(states) == 0 || session.State(states[0]).Finished() {
			return err
		}
		read, err := s.readAddress(ctx, tx, id, frontend)
		if err != nil || read.state != frontendIsPending {
			return err
		}
		target, ok = read.target, true
		if plan := target.Plan(); plan.State != "" && plan.Previous == nil {
			return nil
		}
		return s.registerAddress(ctx, tx, id, frontend)
	})
	if err != nil {
		return appaddress.Target{}, false, err
	}
	return target, ok, nil
}

// lockAddress locks the session, then the frontends, and returns the state of the session, none
// when it has no row.
func (s *Store) lockAddress(ctx context.Context, tx pgx.Tx, id entity.SessionID, frontends []uuid.UUID) ([]string, error) {
	states, err := s.q.LockAddressSession(ctx, tx, id)
	if err != nil {
		return nil, fmt.Errorf("lock the session: %w", err)
	}
	return states, s.claim.LockFrontends(ctx, tx, frontends)
}

func (s *Store) registerAddress(ctx context.Context, tx pgx.Tx, id entity.SessionID, frontend ingressfrontend.FrontendID) error {
	route := runtimeobject.ObjectKey{Kind: appRouteKind, ID: frontend.String()}
	of := entity.RuntimeID{Type: "ingress_frontend", UUID: frontend.UUID()}
	if _, err := s.objects.Register(ctx, tx, route, of); err != nil {
		return err
	}
	_, err := s.objects.Register(ctx, tx, runtimeobject.ObjectKey{Kind: sessionAppServiceKind, ID: id.String()}, id.Runtime())
	return err
}

// addressRead is what was read of a frontend and its state, empty for a frontend that is gone or
// releasing and for a session with no running main kernel.
type addressRead struct {
	target appaddress.Target
	state  string
}

func (s *Store) readAddress(ctx context.Context, db sqlgen.DBTX, id entity.SessionID, frontend ingressfrontend.FrontendID) (addressRead, error) {
	var none addressRead
	t, ok, err := s.addresses.AddressSource(ctx, db, frontend.UUID())
	if err != nil || !ok {
		return none, err
	}
	kernels, err := s.q.AddressMainKernel(ctx, db, id.UUID())
	if err != nil {
		return none, fmt.Errorf("read the main kernel: %w", err)
	}
	if len(kernels) == 0 || !kernels[0].Running {
		return none, nil
	}
	backends, err := s.q.AddressBackends(ctx, db, id.UUID())
	if err != nil {
		return none, fmt.Errorf("read the backends: %w", err)
	}
	target := appaddress.Target{
		Frontend: frontend, EnvironmentID: t.ExecutionEnvironmentID, Subdomain: t.Subdomain, Domain: t.Domain, Port: t.Port,
		Authenticated: t.Authenticated, HasIngressGateway: t.HasIngressGateway, GatewayNamespace: t.GatewayNamespace,
		GatewayName: t.GatewayName, ExtAuthzApplied: t.ExtAuthzApplied, Timeout: s.addressTimeout,
		Backend: entity.NewFieldID[ingressfrontend.BackendKind](t.BackendID),
		Session: &appaddress.Session{ID: id, Kernel: kernelName(kernels[0].ID)},
	}
	if t.PreviousSubdomain != "" {
		target.Previous = &appaddress.PreviousTarget{
			Subdomain: t.PreviousSubdomain, Domain: t.PreviousDomain, Port: t.PreviousPort, Authenticated: t.PreviousAuthenticated,
			HasIngressGateway: t.PreviousHasIngressGateway, GatewayNamespace: t.PreviousGatewayNamespace,
			GatewayName: t.PreviousGatewayName, ExtAuthzApplied: t.PreviousExtAuthzApplied,
		}
	}
	for _, b := range backends {
		target.Backends = append(target.Backends, appaddress.Backend{ID: b.ID, Port: &b.Port})
	}
	return addressRead{target: target, state: t.State}, nil
}

// RecordAddresses records what writing the frontends of a session of state gave, under the lock of
// the session. A frontend whose plan is no longer the one written is left pending, and one that is
// being released is left alone. A cluster that could not be asked writes the failure row of the
// session. While a session of the state has a frontend not tried yet, it wakes the session Machine.
func (s *Store) RecordAddresses(ctx context.Context, state session.State, id entity.SessionID, writes []appaddress.Write) error {
	more := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		frontends := make([]uuid.UUID, 0, len(writes))
		for _, w := range writes {
			frontends = append(frontends, w.Plan.Address.Frontend.UUID())
		}
		if _, err := s.lockAddress(ctx, tx, id, frontends); err != nil {
			return err
		}
		unreached := ""
		for _, w := range writes {
			now, err := s.readAddress(ctx, tx, id, w.Plan.Address.Frontend)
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
		if err := s.recordAddressResult(ctx, tx, addressPass{state: state, id: id, unreached: unreached}); err != nil {
			return err
		}
		var err error
		if more, err = s.q.HasUntriedAddresses(ctx, tx, string(state)); err != nil {
			return fmt.Errorf("find the addresses not tried: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if more {
		s.wake.Notify(sessionType())
	}
	return nil
}

// addressPass is one pass of the write on a session: its state, and why its cluster could not be
// asked, empty when it could.
type addressPass struct {
	state     session.State
	id        entity.SessionID
	unreached string
}

// recordAddressResult writes the failure row of a session whose cluster could not be asked, or the
// row that ends the count of its failures.
func (s *Store) recordAddressResult(ctx context.Context, tx pgx.Tx, p addressPass) error {
	state, id, unreached := p.state, p.id, p.unreached
	if unreached != "" {
		return s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{{
			Target: id.Runtime(), State: sessionState(state), Phase: session.PhaseWriteAddress,
			ErrorCode: session.CodeAddressUnreached, Message: unreached,
		}}})
	}
	last, err := s.q.LastRows(ctx, tx, sqlgen.LastRowsParams{
		TargetType: string(session.Type()), Ids: []uuid.UUID{id.UUID()}, Phase: phaseOf(session.PhaseWriteAddress)})
	if err != nil {
		return fmt.Errorf("read the last row of the phase: %w", err)
	}
	// The last row may be the failure of another transition, which moved the session during the
	// write: only a failure that kept it in this state is one of the write.
	if len(last) == 0 || last[0].Result != string(history.ResultFailure) ||
		last[0].FromState.String != string(state) || last[0].ToState != string(state) {
		return nil
	}
	return s.history.Record(ctx, tx, history.Changes{States: []history.StateChange{{
		Target: id.Runtime(), From: lifecycle.State(state), To: lifecycle.State(state),
		Result: history.ResultSuccess, Phase: session.PhaseWriteAddress,
	}}})
}
