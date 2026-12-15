// Package sessionapi holds what the REST handler and the GraphQL resolver of the session share:
// the operations they call and the errors of a request the schema cannot refuse.
package sessionapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Ops are the operations of the session the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[session.CreateInput, session.Session]
	capability.Getter[entity.SessionID, session.Session]
	capability.Updater[entity.SessionID, session.UpdateInput, session.UpdateItem, session.Session]
	capability.GlobalOffsetSearcher[session.SearchInput, session.Session]
	capability.ScopedOffsetSearcher[session.Scope, session.SearchInput, session.Session]
	// MySearch searches the sessions of the acting user.
	MySearch(ctx context.Context, in session.SearchInput) (query.Result[session.Session], error)
	// Terminate requests the end of a session.
	Terminate(ctx context.Context, req session.TerminateRequest) (session.Session, error)
	// PartialBulkTerminate requests the end of each session of items.
	PartialBulkTerminate(ctx context.Context, items []session.TerminateRequest) (query.Partial[entity.SessionID, session.Session], error)
	// Details reads the detail of each session of ids in one read. A session the acting user
	// cannot read is in Failed.
	Details(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Detail], error)
	// KernelGroupsOf reads the kernel groups of each session of ids in one read.
	KernelGroupsOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelGroupList], error)
	// KernelsOf reads the kernels of each session of ids in one read.
	KernelsOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelList], error)
	// BulkGetKernels reads kernels by id under the READ of the session of each kernel.
	BulkGetKernels(ctx context.Context, ids []entity.KernelID) (query.Partial[entity.KernelID, session.Kernel], error)
	// BulkGetKernelGroups reads kernel groups by id under the READ of the session of each group.
	BulkGetKernelGroups(ctx context.Context, ids []entity.KernelGroupID) (query.Partial[entity.KernelGroupID, session.KernelGroup], error)
	// KernelGroups reads the kernel groups of a session.
	KernelGroups(ctx context.Context, id entity.SessionID) ([]session.KernelGroup, error)
	// Kernels reads the kernels of a session.
	Kernels(ctx context.Context, id entity.SessionID) ([]session.Kernel, error)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// DetailsOf reads the detail of each session in one read, by session id. A session that failed
// to read is the error.
func DetailsOf(ctx context.Context, ops Ops, ids []entity.SessionID) (map[entity.SessionID]session.Detail, error) {
	res, err := ops.Details(ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	out := make(map[entity.SessionID]session.Detail, len(res.Successes))
	for _, d := range res.Successes {
		out[d.SessionID] = d
	}
	return out, nil
}
