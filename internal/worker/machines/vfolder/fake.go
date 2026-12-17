package vfoldermachine

import (
	"context"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// Fake is a StorageProxy that keeps the operations in memory and reports each with the Reply of
// its OperationID, succeeded when Reply is nil. A request repeated after a failed status is
// answered again. Build it with NewFake.
type Fake struct {
	// Reply returns the status of a request by its OperationID.
	Reply func(operationID string) vfolder.Status

	mu   sync.Mutex
	done map[string]vfolder.Status
}

// NewFake returns a Fake whose requests all succeed.
func NewFake() *Fake {
	return &Fake{done: make(map[string]vfolder.Status)}
}

func (f *Fake) answer(id string) vfolder.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.done[id]; ok && st.State != vfolder.ObservedFailed {
		return st
	}
	st := vfolder.Status{ID: id, State: vfolder.ObservedSucceeded}
	if f.Reply != nil {
		st = f.Reply(id)
		st.ID = id
	}
	f.done[id] = st
	return st
}

// CreateFolder records the operation and returns its status.
func (f *Fake) CreateFolder(_ context.Context, req vfolder.FolderRequest) (vfolder.Status, error) {
	return f.answer(req.OperationID), nil
}

// CloneFolder records the operation and returns its status.
func (f *Fake) CloneFolder(_ context.Context, req vfolder.CloneRequest) (vfolder.Status, error) {
	return f.answer(req.OperationID), nil
}

// PurgeFolder records the operation and returns its status.
func (f *Fake) PurgeFolder(_ context.Context, req vfolder.FolderRequest) (vfolder.Status, error) {
	return f.answer(req.OperationID), nil
}

// CreateUserDirectory records the operation and returns its status.
func (f *Fake) CreateUserDirectory(_ context.Context, req vfolder.UserDirectoryRequest) (vfolder.Status, error) {
	return f.answer(req.OperationID), nil
}

// ListOperations returns the status of each operation of queries that was requested.
func (f *Fake) ListOperations(_ context.Context, queries []vfolder.OperationQuery) ([]vfolder.Listing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]vfolder.Listing, 0, len(queries))
	for _, q := range queries {
		if st, ok := f.done[q.ID]; ok {
			out = append(out, vfolder.Listing{ID: q.ID, Status: st})
		}
	}
	return out, nil
}
