package vfoldermachine

import (
	"context"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// request is what an Action asks the Storage Proxy for one vfolder.
type request func(ctx context.Context, w vfolder.Work) (vfolder.Status, error)

// requestOf returns the request of the operation. createFolder, cloneFolder and purgeFolder use it
// to ask for the first time, and poll to ask again for an operation the Storage Proxy will not run.
func requestOf(proxy StorageProxy, op vfolder.Operation) request {
	return func(ctx context.Context, w vfolder.Work) (vfolder.Status, error) {
		id := vfolder.OperationID(op, w.ID)
		switch op {
		case vfolder.OperationCreateFolder:
			return proxy.CreateFolder(ctx, vfolder.FolderRequest{
				OperationID: id, Folder: w.Folder, MaxQuotaScopeSize: w.MaxQuotaScopeSize, Mode: vfolder.DefaultFolderMode,
			})
		case vfolder.OperationCloneFolder:
			if w.Source == nil {
				return vfolder.Status{ID: id, State: vfolder.ObservedFailed, Code: vfolder.CodeSourcePathMissing, Message: "the source folder is not known"}, nil
			}
			return proxy.CloneFolder(ctx, vfolder.CloneRequest{
				OperationID: id, Source: *w.Source, Folder: w.Folder, MaxQuotaScopeSize: w.MaxQuotaScopeSize, Mode: vfolder.DefaultFolderMode,
			})
		case vfolder.OperationPurgeFolder:
			if w.Folder.RelativePath == "" {
				if paths, ok := proxy.(pathRequirer); ok && w.PathMissing && paths.Serves(w.Folder.VolumeName) {
					return vfolder.Status{}, fmt.Errorf("the folder of the vfolder %s was made on the volume %q, which a Storage Proxy serves, and its relative path is not recorded: it cannot be purged", w.ID, w.Folder.VolumeName)
				}
				return vfolder.Status{ID: id, State: vfolder.ObservedSucceeded}, nil
			}
			return proxy.PurgeFolder(ctx, vfolder.FolderRequest{OperationID: id, Folder: w.Folder})
		case vfolder.OperationCreateUserDirectory:
			return vfolder.Status{}, fmt.Errorf("vfolder machine: the operation %s is of a user directory, not of a vfolder", op)
		}
		return vfolder.Status{}, fmt.Errorf("vfolder machine: no request for the operation %s", op)
	}
}

// requester runs the request of an Action for its rows and records what the Storage Proxy
// answers: the status as the report of the operation, and an error as a failure row that Retry
// backs off. The operation is registered, and the registration committed, before the request.
// A status failed that the vfolder does not take as final (retryFailed) is a failure
// row too.
type requester struct {
	store       Store
	op          vfolder.Operation
	state       lifecycle.State
	phase       string
	retryFailed bool
}

func (q requester) run(ctx context.Context, rows []Row, req request) ([]reconcile.Result, error) {
	store := q.store
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	works, err := store.Load(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[entity.VFolderID]vfolder.Work, len(works))
	for _, w := range works {
		byID[w.ID] = w
	}
	registered := make([]entity.VFolderID, 0, len(works))
	for _, w := range works {
		registered = append(registered, w.ID)
	}
	if err := store.Register(ctx, q.op, registered); err != nil {
		return nil, err
	}
	statuses := make(map[entity.VFolderID]vfolder.Status)
	var failures []vfolder.Failure
	out := make([]reconcile.Result, len(rows))
	for i, id := range ids {
		w, ok := byID[id]
		if !ok {
			out[i] = reconcile.Result{Kind: reconcile.Stale}
			continue
		}
		st, err := req(ctx, w)
		switch {
		case err != nil:
			failures = append(failures, vfolder.Failure{ID: id, Code: vfolder.CodeStorageUnavailable, Message: err.Error()})
			out[i] = reconcile.Result{Kind: reconcile.Retry}
		case st.State == vfolder.ObservedFailed && q.retryFailed:
			statuses[id] = st
			failures = append(failures, vfolder.Failure{ID: id, Code: st.Code, Message: st.Message})
			out[i] = reconcile.Result{Kind: reconcile.Retry}
		case st.State == vfolder.ObservedRunning:
			statuses[id] = st
			out[i] = reconcile.Result{Kind: reconcile.Done}
		default:
			statuses[id] = st
			out[i] = reconcile.Result{Kind: reconcile.Applied}
		}
	}
	if len(statuses) > 0 {
		if err := store.Observe(ctx, q.op, statuses); err != nil {
			return nil, err
		}
	}
	if len(failures) > 0 {
		if err := store.RecordFailures(ctx, q.state, q.phase, failures); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// createFolder asks the Storage Proxy for the folder of a creating vfolder with no source.
type createFolder struct {
	store Store
	proxy StorageProxy
}

func (createFolder) Phase() string { return vfolder.PhaseCreateFolder }

func (createFolder) State() lifecycle.State { return vfolder.StateCreating }

func (a createFolder) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.CreateFolderCandidates(ctx, b.Base, b.Max, limit+len(skip))
	if err != nil {
		return nil, err
	}
	return skipping(ids, skip, limit), nil
}

// Apply returns Done for a request that is running, Applied for one that reported, Retry for
// one that failed to reach the Storage Proxy and Stale for a vfolder that is not creating.
func (a createFolder) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	return requester{store: a.store, op: vfolder.OperationCreateFolder, state: vfolder.StateCreating, phase: vfolder.PhaseCreateFolder}.run(ctx, rows,
		requestOf(a.proxy, vfolder.OperationCreateFolder))
}

// cloneFolder asks the Storage Proxy to copy the folder of the source into a creating vfolder.
type cloneFolder struct {
	store Store
	proxy StorageProxy
}

func (cloneFolder) Phase() string { return vfolder.PhaseCloneFolder }

func (cloneFolder) State() lifecycle.State { return vfolder.StateCreating }

func (a cloneFolder) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.CloneFolderCandidates(ctx, b.Base, b.Max, limit+len(skip))
	if err != nil {
		return nil, err
	}
	return skipping(ids, skip, limit), nil
}

// Apply has the results of createFolder.Apply.
func (a cloneFolder) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	return requester{store: a.store, op: vfolder.OperationCloneFolder, state: vfolder.StateCreating, phase: vfolder.PhaseCloneFolder}.run(ctx, rows,
		requestOf(a.proxy, vfolder.OperationCloneFolder))
}

// purgeFolder asks the Storage Proxy to delete the folder of a purging vfolder. A vfolder with
// no recorded relative path has no folder when its create or clone failed with a code other than
// CodePathMissing, so the operation succeeds with no request. When a create or clone succeeded, or
// failed with CodePathMissing, on a volume a Storage Proxy serves and the path is missing
// (Work.PathMissing), it is an error, retried with a failure row, since the folder exists at a path
// nobody recorded (requestOf).
type purgeFolder struct {
	store Store
	proxy StorageProxy
}

func (purgeFolder) Phase() string { return vfolder.PhasePurgeFolder }

func (purgeFolder) State() lifecycle.State { return lifecycle.StatePurging }

func (a purgeFolder) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.PurgeFolderCandidates(ctx, b.Base, b.Max, limit+len(skip))
	if err != nil {
		return nil, err
	}
	return skipping(ids, skip, limit), nil
}

// Apply has the results of createFolder.Apply, and Retry for a delete that failed.
func (a purgeFolder) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	return requester{store: a.store, op: vfolder.OperationPurgeFolder, state: lifecycle.StatePurging, phase: vfolder.PhasePurgeFolder, retryFailed: true}.run(ctx, rows,
		requestOf(a.proxy, vfolder.OperationPurgeFolder))
}

// poll asks the Storage Proxy again for the operations that reported running.
type poll struct {
	store Store
	proxy StorageProxy
	phase string
	state lifecycle.State
	ops   []vfolder.Operation
}

func (a poll) Phase() string { return a.phase }

func (a poll) State() lifecycle.State { return a.state }

func (a poll) Candidates(ctx context.Context, _ reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.RunningCandidates(ctx, a.state, limit+len(skip))
	if err != nil {
		return nil, err
	}
	return skipping(ids, skip, limit), nil
}

// opsOf returns the operations of the vfolder that the poll follows: a vfolder made from a source
// has its clone, any other its create.
func (a poll) opsOf(w vfolder.Work) []vfolder.Operation {
	out := make([]vfolder.Operation, 0, len(a.ops))
	for _, op := range a.ops {
		if (op == vfolder.OperationCloneFolder && !w.Clone) || (op == vfolder.OperationCreateFolder && w.Clone) {
			continue
		}
		out = append(out, op)
	}
	return out
}

// Apply records the reports that left running and returns Applied for a vfolder that has one,
// Done for one that still runs, and Retry for one whose report could not be used or whose request
// could not be made again. A Listing to Resend makes the request of its operation again: the
// Storage Proxy picks the next attempt, and the new status is the report.
func (a poll) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	works, err := a.store.Load(ctx, ids)
	if err != nil {
		return nil, err
	}
	queries := make([]vfolder.OperationQuery, 0, len(works)*len(a.ops))
	byID := make(map[entity.VFolderID]vfolder.Work, len(works))
	for _, w := range works {
		byID[w.ID] = w
		for _, op := range a.opsOf(w) {
			queries = append(queries, vfolder.OperationQuery{ID: vfolder.OperationID(op, w.ID), Volume: w.Folder.VolumeName})
		}
	}
	listed, err := a.proxy.ListOperations(ctx, queries)
	if err != nil {
		return nil, fmt.Errorf("list the storage operations: %w", err)
	}
	byKey := make(map[string]vfolder.Listing, len(listed))
	for _, l := range listed {
		byKey[l.ID] = l
	}
	var failures []vfolder.Failure
	out := make([]reconcile.Result, len(ids))
	for i, id := range ids {
		out[i] = reconcile.Result{Kind: reconcile.Done}
		w, ok := byID[id]
		if !ok {
			out[i] = reconcile.Result{Kind: reconcile.Stale}
			continue
		}
		for _, op := range a.opsOf(w) {
			l, ok := byKey[vfolder.OperationID(op, id)]
			if !ok {
				continue
			}
			st := l.Status
			if l.Err == nil && l.Resend {
				st, l.Err = requestOf(a.proxy, op)(ctx, w)
			}
			if l.Err != nil {
				failures = append(failures, vfolder.Failure{ID: id, Code: vfolder.CodeStorageUnavailable, Message: l.Err.Error()})
				out[i] = reconcile.Result{Kind: reconcile.Retry}
				continue
			}
			if st.State == vfolder.ObservedRunning {
				continue
			}
			if err := a.store.Observe(ctx, op, map[entity.VFolderID]vfolder.Status{id: st}); err != nil {
				return nil, err
			}
			out[i] = reconcile.Result{Kind: reconcile.Applied}
		}
	}
	if len(failures) > 0 {
		if err := a.store.RecordFailures(ctx, a.state, a.phase, failures); err != nil {
			return nil, err
		}
	}
	return out, nil
}
