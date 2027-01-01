package sessionmachine

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// AddressStore is the store of the app addresses of the sessions (`store/worker/session`).
type AddressStore interface {
	AddressCandidates(ctx context.Context, a session.ActionScan) ([]entity.SessionID, error)
	PendingFrontends(ctx context.Context, id entity.SessionID) ([]ingressfrontend.FrontendID, error)
	// AddressTarget also registers the objects the write makes. ok is false when there is nothing
	// to write.
	AddressTarget(ctx context.Context, id entity.SessionID, frontend ingressfrontend.FrontendID) (appaddress.Target, bool, error)
	RecordAddresses(ctx context.Context, state session.State, id entity.SessionID, writes []appaddress.Write) error
}

// AddressActions returns the Actions that write the pending ingress frontends of the sessions
// whose main kernel runs, one for each state such a kernel is in.
func AddressActions(store AddressStore, writer appaddress.Writer) ([]reconcile.Action[session.State, session.DesiredState], error) {
	if store == nil || writer == nil {
		return nil, errors.New("session address actions: store and address writer are required")
	}
	return []reconcile.Action[session.State, session.DesiredState]{
		writeAddress{store: store, writer: writer, state: session.StateCreating},
		writeAddress{store: store, writer: writer, state: session.StateRunning},
	}, nil
}

// writeAddress writes the pending ingress frontends of the sessions of one state.
type writeAddress struct {
	store  AddressStore
	writer appaddress.Writer
	state  session.State
}

func (writeAddress) Phase() string          { return session.PhaseWriteAddress }
func (a writeAddress) State() session.State { return a.state }

func (a writeAddress) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	skipped, err := sessionIDs(skip)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.AddressCandidates(ctx, session.ActionScan{
		Scan: session.Scan{Base: b.Base, Maximum: b.Max, Limit: limit}, Phase: a.Phase(), State: a.state, Skip: skipped})
	if err != nil {
		return nil, err
	}
	return sessionRuntimeIDs(ids), nil
}

// Apply returns Retry for a session whose cluster could not be asked, Stale for one with nothing
// to write and Wait for any other. It is not Applied once recorded: the loop would leave the
// session out for the poll interval, and a frontend pended meanwhile would wait.
func (a writeAddress) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	list, err := sessionIDs(ids)
	if err != nil {
		return nil, err
	}
	batch := a.writer.NewBatch()
	out := make([]reconcile.Result, 0, len(rows))
	for _, id := range list {
		kind, err := a.session(ctx, id, batch)
		if err != nil {
			return nil, err
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}

// session writes and records the pending frontends of one session.
func (a writeAddress) session(ctx context.Context, id entity.SessionID, batch appaddress.Batch) (reconcile.ResultKind, error) {
	frontends, err := a.store.PendingFrontends(ctx, id)
	if err != nil {
		return "", err
	}
	writes := make([]appaddress.Write, 0, len(frontends))
	unreached, deferred := false, false
	for _, frontend := range frontends {
		target, ok, err := a.store.AddressTarget(ctx, id, frontend)
		if err != nil {
			return "", err
		}
		if !ok {
			continue
		}
		w := batch.Write(ctx, target.Plan())
		if w.Deferred {
			deferred = true
			continue
		}
		unreached = unreached || w.Unreached
		writes = append(writes, w)
	}
	if len(writes) == 0 {
		// A deferred write is tried again at the next wake-up or poll, with no failure row.
		if deferred {
			return reconcile.Wait, nil
		}
		return reconcile.Stale, nil
	}
	if err := a.store.RecordAddresses(ctx, a.state, id, writes); err != nil {
		return "", err
	}
	if unreached {
		return reconcile.Retry, nil
	}
	return reconcile.Wait, nil
}
