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
	// Allocation reads the requested and used slots of the current kernels, summed by slot.
	Allocation(ctx context.Context, id entity.SessionID) ([]session.SlotTotal, error)
	// Detail reads the domain, the main kernel group and the allocation of a session.
	Detail(ctx context.Context, id entity.SessionID) (session.Detail, error)
	// KernelGroups reads the kernel groups of a session.
	KernelGroups(ctx context.Context, id entity.SessionID) ([]session.KernelGroup, error)
	// CurrentKernels reads the current kernels of a session.
	CurrentKernels(ctx context.Context, id entity.SessionID) ([]session.Kernel, error)
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator
// (in, not_in and the case-insensitive ones): query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg(msg)
}
