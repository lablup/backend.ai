package vfoldermachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// UserDirectoryStore is the store of the Machine of the user directory (`store/worker/vfolder`).
type UserDirectoryStore interface {
	CurrentUserDirectories(ctx context.Context, ids []entity.UserDirectoryID) ([]Row, error)
	CreateUserDirectoryCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserDirectoryID, error)
	RunningUserDirectoryCandidates(ctx context.Context, limit int) ([]entity.UserDirectoryID, error)
	FinishUserDirectoryCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserDirectoryID, error)
	FailUserDirectoryCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserDirectoryID, error)
	LoadUserDirectories(ctx context.Context, ids []entity.UserDirectoryID) ([]vfolder.UserDirectoryWork, error)
	RegisterUserDirectories(ctx context.Context, works []vfolder.UserDirectoryWork) ([]vfolder.UserDirectoryWork, error)
	ObserveUserDirectories(ctx context.Context, reports []vfolder.UserDirectoryReport) error
	RecordUserDirectoryFailures(ctx context.Context, phase string, failures []vfolder.UserDirectoryFailure) error
	FinishUserDirectories(ctx context.Context, ids []entity.UserDirectoryID) ([]entity.UserDirectoryID, error)
	FailUserDirectories(ctx context.Context, ids []entity.UserDirectoryID) ([]entity.UserDirectoryID, error)
}

// UserDirectoryProxy is the Storage Proxy as the Machine of the user directory uses it. A
// request is idempotent by its OperationID, and its errors and statuses are those of
// StorageProxy.
type UserDirectoryProxy interface {
	CreateUserDirectory(ctx context.Context, req vfolder.UserDirectoryRequest) (vfolder.Status, error)
	ListOperations(ctx context.Context, queries []vfolder.OperationQuery) ([]vfolder.Listing, error)
}

// UserDirectoryMachine is the Machine of the user directory, a field of the vfolder. Build it
// with NewUserDirectory.
type UserDirectoryMachine struct {
	store   UserDirectoryStore
	steps   []reconcile.Step[lifecycle.State, lifecycle.DesiredState]
	actions []reconcile.Action[lifecycle.State, lifecycle.DesiredState]
}

// NewUserDirectory returns the Machine of the user directory on store and proxy.
func NewUserDirectory(store UserDirectoryStore, proxy UserDirectoryProxy) (*UserDirectoryMachine, error) {
	if store == nil {
		return nil, errors.New("user directory machine: store is required")
	}
	if proxy == nil {
		return nil, errors.New("user directory machine: proxy is required")
	}
	m := &UserDirectoryMachine{store: store}
	for _, t := range vfolder.UserDirectoryTransitions() {
		switch t.Phase {
		case vfolder.PhaseFinishUserDirectory:
			m.steps = append(m.steps, finishUserDirectory{store: store, t: t})
		case vfolder.PhaseFailUserDirectory:
			m.steps = append(m.steps, failUserDirectory{store: store, t: t})
		default:
			return nil, fmt.Errorf("user directory machine: no step for the phase %s from %s", t.Phase, t.From)
		}
	}
	m.actions = []reconcile.Action[lifecycle.State, lifecycle.DesiredState]{
		createUserDirectory{store: store, proxy: proxy},
		pollUserDirectory{store: store, proxy: proxy},
	}
	return m, nil
}

// Type returns the user directory, a field of the vfolder.
func (m *UserDirectoryMachine) Type() entity.Type { return vfolder.UserDirectoryType() }

// Current reads the rows of the user directories of ids.
func (m *UserDirectoryMachine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := directoryIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.CurrentUserDirectories(ctx, list)
}

// Steps returns the Steps finish and fail.
func (m *UserDirectoryMachine) Steps() []reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	return m.steps
}

// Actions returns the Actions create_user_directory and poll_user_directory.
func (m *UserDirectoryMachine) Actions() []reconcile.Action[lifecycle.State, lifecycle.DesiredState] {
	return m.actions
}

func directoryIDs(ids []entity.RuntimeID) ([]entity.UserDirectoryID, error) {
	out := make([]entity.UserDirectoryID, 0, len(ids))
	for _, r := range ids {
		if r.Type != vfolder.UserDirectoryType() {
			return nil, fmt.Errorf("user directory machine: %w", &entity.KindMismatchError{Want: vfolder.UserDirectoryType(), Got: r.Type})
		}
		out = append(out, entity.NewFieldID[entity.UserDirectoryKind](r.UUID))
	}
	return out, nil
}

func directoryRowIDs(rows []Row) ([]entity.UserDirectoryID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return directoryIDs(ids)
}

func directoryRuntimeIDs(ids []entity.UserDirectoryID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, entity.RuntimeID{Type: id.FieldType(), UUID: id.UUID()})
	}
	return out
}

// directoryResults is the Done or Stale result of each row for the ids a move returned.
func directoryResults(rows []Row, moved []entity.UserDirectoryID) []reconcile.Result {
	done := make(map[entity.RuntimeID]struct{}, len(moved))
	for _, id := range directoryRuntimeIDs(moved) {
		done[id] = struct{}{}
	}
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		if _, ok := done[r.ID]; ok {
			kind = reconcile.Done
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out
}

func skippingDirectories(ids []entity.UserDirectoryID, skip []entity.RuntimeID, limit int) []entity.RuntimeID {
	skipped := make(map[entity.RuntimeID]struct{}, len(skip))
	for _, s := range skip {
		skipped[s] = struct{}{}
	}
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, r := range directoryRuntimeIDs(ids) {
		if _, ok := skipped[r]; !ok && len(out) < limit {
			out = append(out, r)
		}
	}
	return out
}

type directoryTransition = worker.Transition[lifecycle.State, lifecycle.DesiredState]

// finishUserDirectory moves a creating user directory whose operation succeeded to ready.
type finishUserDirectory struct {
	store UserDirectoryStore
	t     directoryTransition
}

func (s finishUserDirectory) Transition() directoryTransition { return s.t }

func (s finishUserDirectory) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.FinishUserDirectoryCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return directoryRuntimeIDs(ids), nil
}

// Apply returns Done for a moved user directory and Stale for any other.
func (s finishUserDirectory) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := directoryRowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.FinishUserDirectories(ctx, ids)
	if err != nil {
		return nil, err
	}
	return directoryResults(rows, moved), nil
}

// failUserDirectory moves a creating user directory whose operation failed to failed, with the
// reason of the report in the history.
type failUserDirectory struct {
	store UserDirectoryStore
	t     directoryTransition
}

func (s failUserDirectory) Transition() directoryTransition { return s.t }

func (s failUserDirectory) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.FailUserDirectoryCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return directoryRuntimeIDs(ids), nil
}

// Apply returns Done for a moved user directory and Stale for any other.
func (s failUserDirectory) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := directoryRowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.FailUserDirectories(ctx, ids)
	if err != nil {
		return nil, err
	}
	return directoryResults(rows, moved), nil
}

// requestUserDirectory asks the Storage Proxy for the creation of the user directory of w. A
// user with no container uid is a failed status with no request.
func requestUserDirectory(ctx context.Context, proxy UserDirectoryProxy, w vfolder.UserDirectoryWork) (vfolder.Status, error) {
	id := w.OperationID()
	if w.UID == 0 {
		return vfolder.Status{ID: id, State: vfolder.ObservedFailed, Code: vfolder.CodeUIDMissing, Message: "the user has no container uid"}, nil
	}
	return proxy.CreateUserDirectory(ctx, vfolder.UserDirectoryRequest{OperationID: id, Folder: w.Folder, UserID: w.UserID, UID: w.UID})
}

// createUserDirectory asks the Storage Proxy for the directory of a creating user directory.
type createUserDirectory struct {
	store UserDirectoryStore
	proxy UserDirectoryProxy
}

func (createUserDirectory) Phase() string { return vfolder.PhaseCreateUserDirectory }

func (createUserDirectory) State() lifecycle.State { return vfolder.StateCreating }

func (a createUserDirectory) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.CreateUserDirectoryCandidates(ctx, b.Base, b.Max, limit+len(skip))
	if err != nil {
		return nil, err
	}
	return skippingDirectories(ids, skip, limit), nil
}

// Apply returns Done for a request that is running, Applied for one that reported, Retry for one
// that failed to reach the Storage Proxy and Stale for a user directory that is not creating, or
// that a fail moved before the registration. The operation is registered, and the registration
// committed, before the request, and only a registered work is requested.
func (a createUserDirectory) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := directoryRowIDs(rows)
	if err != nil {
		return nil, err
	}
	works, err := a.store.LoadUserDirectories(ctx, ids)
	if err != nil {
		return nil, err
	}
	works, err = a.store.RegisterUserDirectories(ctx, works)
	if err != nil {
		return nil, err
	}
	byID := make(map[entity.UserDirectoryID]vfolder.UserDirectoryWork, len(works))
	for _, w := range works {
		byID[w.ID] = w
	}
	var reports []vfolder.UserDirectoryReport
	var failures []vfolder.UserDirectoryFailure
	out := make([]reconcile.Result, len(rows))
	for i, id := range ids {
		w, ok := byID[id]
		if !ok {
			out[i] = reconcile.Result{Kind: reconcile.Stale}
			continue
		}
		st, err := requestUserDirectory(ctx, a.proxy, w)
		switch {
		case err != nil:
			failures = append(failures, vfolder.UserDirectoryFailure{ID: id, Code: vfolder.CodeStorageUnavailable, Message: err.Error()})
			out[i] = reconcile.Result{Kind: reconcile.Retry}
		case st.State == vfolder.ObservedRunning:
			reports = append(reports, vfolder.UserDirectoryReport{Work: w, Status: st})
			out[i] = reconcile.Result{Kind: reconcile.Done}
		default:
			reports = append(reports, vfolder.UserDirectoryReport{Work: w, Status: st})
			out[i] = reconcile.Result{Kind: reconcile.Applied}
		}
	}
	if err := a.record(ctx, reports, failures); err != nil {
		return nil, err
	}
	return out, nil
}

func (a createUserDirectory) record(ctx context.Context, reports []vfolder.UserDirectoryReport, failures []vfolder.UserDirectoryFailure) error {
	if len(reports) > 0 {
		if err := a.store.ObserveUserDirectories(ctx, reports); err != nil {
			return err
		}
	}
	if len(failures) > 0 {
		return a.store.RecordUserDirectoryFailures(ctx, vfolder.PhaseCreateUserDirectory, failures)
	}
	return nil
}

// pollUserDirectory asks the Storage Proxy again for the operations that reported running.
type pollUserDirectory struct {
	store UserDirectoryStore
	proxy UserDirectoryProxy
}

func (pollUserDirectory) Phase() string { return vfolder.PhasePollUserDirectory }

func (pollUserDirectory) State() lifecycle.State { return vfolder.StateCreating }

func (a pollUserDirectory) Candidates(ctx context.Context, _ reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.RunningUserDirectoryCandidates(ctx, limit+len(skip))
	if err != nil {
		return nil, err
	}
	return skippingDirectories(ids, skip, limit), nil
}

// Apply records the reports that left running and returns Applied for a user directory that has
// one, Done for one that still runs, and Retry for one whose report could not be used or whose
// request could not be made again. A Listing to Resend makes the request again: the Storage Proxy
// picks the next attempt, and the new status is the report.
func (a pollUserDirectory) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := directoryRowIDs(rows)
	if err != nil {
		return nil, err
	}
	works, err := a.store.LoadUserDirectories(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[entity.UserDirectoryID]vfolder.UserDirectoryWork, len(works))
	queries := make([]vfolder.OperationQuery, 0, len(works))
	for _, w := range works {
		byID[w.ID] = w
		queries = append(queries, vfolder.OperationQuery{ID: w.OperationID(), Volume: w.Folder.VolumeName})
	}
	listed, err := a.proxy.ListOperations(ctx, queries)
	if err != nil {
		return nil, fmt.Errorf("list the storage operations: %w", err)
	}
	byKey := make(map[string]vfolder.Listing, len(listed))
	for _, l := range listed {
		byKey[l.ID] = l
	}
	var reports []vfolder.UserDirectoryReport
	var failures []vfolder.UserDirectoryFailure
	out := make([]reconcile.Result, len(ids))
	for i, id := range ids {
		w, ok := byID[id]
		if !ok {
			out[i] = reconcile.Result{Kind: reconcile.Stale}
			continue
		}
		out[i] = reconcile.Result{Kind: reconcile.Done}
		l, ok := byKey[w.OperationID()]
		if !ok {
			continue
		}
		st := l.Status
		if l.Err == nil && l.Resend {
			st, l.Err = requestUserDirectory(ctx, a.proxy, w)
		}
		switch {
		case l.Err != nil:
			failures = append(failures, vfolder.UserDirectoryFailure{ID: id, Code: vfolder.CodeStorageUnavailable, Message: l.Err.Error()})
			out[i] = reconcile.Result{Kind: reconcile.Retry}
		case st.State != vfolder.ObservedRunning:
			reports = append(reports, vfolder.UserDirectoryReport{Work: w, Status: st})
			out[i] = reconcile.Result{Kind: reconcile.Applied}
		}
	}
	if len(reports) > 0 {
		if err := a.store.ObserveUserDirectories(ctx, reports); err != nil {
			return nil, err
		}
	}
	if len(failures) > 0 {
		if err := a.store.RecordUserDirectoryFailures(ctx, vfolder.PhasePollUserDirectory, failures); err != nil {
			return nil, err
		}
	}
	return out, nil
}
