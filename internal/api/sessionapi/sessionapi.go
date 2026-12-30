// Package sessionapi holds what the REST handler and the GraphQL resolver of the session share:
// the operations they call and the errors of a request the schema cannot refuse.
package sessionapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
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
	capability.ParentLister[session.Scope, session.SearchInput, session.Session]
	// MySearch searches the sessions of the acting user.
	MySearch(ctx context.Context, in session.SearchInput) (query.Result[session.Session], error)
	capability.GlobalExporter[session.ExportInput, session.Session]
	capability.ScopedExporter[session.Scope, session.ExportInput, session.Session]
	// MyExport streams the sessions of the acting user the search of in matches to sink.
	MyExport(ctx context.Context, in session.ExportInput, sink export.Sink[session.Session]) error
	// Terminate requests the end of a session.
	Terminate(ctx context.Context, req session.TerminateRequest) (session.Session, error)
	// PartialBulkTerminate requests the end of each session of items.
	PartialBulkTerminate(ctx context.Context, items []session.TerminateRequest) (query.Partial[entity.SessionID, session.Session], error)
	// Stop requests the stop of an interactive session.
	Stop(ctx context.Context, id entity.SessionID) (session.Session, error)
	// Start requests the start of a stopped interactive session.
	Start(ctx context.Context, id entity.SessionID) (session.Session, error)
	// StartApp records a request to start an app of a running session.
	StartApp(ctx context.Context, id entity.SessionID, in session.StartAppInput) (session.AppRequest, error)
	// StopApp records a request to stop an app of a running session.
	StopApp(ctx context.Context, id entity.SessionID, name string) (session.AppRequest, error)
	// ListAppRequests searches the requests of the apps of a session.
	ListAppRequests(ctx context.Context, id entity.SessionID, in session.AppRequestSearchInput) (query.Result[session.AppRequest], error)
	// GetAppRequest reads one request of an app.
	GetAppRequest(ctx context.Context, id session.AppRequestID) (session.AppRequest, error)
	capability.GlobalAggregator[session.AggregateInput]
	// ScopedAggregates answers the aggregate for each scope, in request order; a scope that
	// cannot be answered has its reason in Err.
	ScopedAggregates(ctx context.Context, in session.ScopedAggregateInput) ([]session.ScopedAggregate, error)
	// ComputeSchedule decides whether each kernel of a session that would be created fits the
	// agents of the resource group, without creating it.
	ComputeSchedule(ctx context.Context, in session.ComputeInput) ([]session.KernelFit, error)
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
	// KernelDevicesOf reads the GPUs of each kernel of ids under the READ of its session. The
	// identity and the location of a device need the READ of its agent.
	KernelDevicesOf(ctx context.Context, ids []entity.KernelID) (query.Partial[entity.KernelID, session.KernelDeviceList], error)
	// BulkGetKernelDevices reads GPUs kernels got by their own id, under the same rules.
	BulkGetKernelDevices(ctx context.Context, ids []session.ReceivedDeviceID) (query.Partial[session.ReceivedDeviceID, session.ReceivedDevice], error)
	// KernelGroups reads the kernel groups of a session.
	KernelGroups(ctx context.Context, id entity.SessionID) ([]session.KernelGroup, error)
	// Kernels reads the kernels of a session.
	Kernels(ctx context.Context, id entity.SessionID) ([]session.Kernel, error)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// UnsupportedIncludeEmpty is the message of a group with include_empty set, which is not
// supported yet.
const UnsupportedIncludeEmpty = "includeEmpty of a group is not supported"

// InvalidFilter is the error of a filter or a scope the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(session.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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

// CreateItem is one item of a partial bulk create: the input, or Err when the request of the
// item could not be turned into one.
type CreateItem struct {
	Input session.CreateInput
	Err   error
}

// PartialBulkCreate creates each item with ops.Create, so an item that names a template is
// filled with it as a single create is. An item that fails, or that has an Err, is in Failed
// with its index and does not undo the others.
func PartialBulkCreate(ctx context.Context, ops Ops, items []CreateItem) (query.Partial[int, session.Session], error) {
	if len(items) == 0 || len(items) > session.MaxBulkItems {
		return query.Partial[int, session.Session]{}, InvalidInput(errcode.Create, "a bulk create takes from 1 to 100 items")
	}
	var out query.Partial[int, session.Session]
	for i, it := range items {
		if it.Err != nil {
			out.Failed = append(out.Failed, query.Failure[int]{ID: i, Err: it.Err})
			continue
		}
		created, err := ops.Create(ctx, it.Input)
		if err != nil {
			out.Failed = append(out.Failed, query.Failure[int]{ID: i, Err: err})
			continue
		}
		out.Successes = append(out.Successes, created)
	}
	return out, nil
}

// SessionCheckLister reads the idle check results of sessions.
type SessionCheckLister interface {
	ListSessionChecks(ctx context.Context, in idlechecker.SessionCheckListInput) (idlechecker.SessionCheckLists, error)
}

// IdleChecksOf reads one page of the idle check results of the one session of in. It is the path
// of `Session.idleChecks` and of the REST search of the idle checks of a session. in.Skip leaves
// out the parts of the answer the caller does not read.
func IdleChecksOf(ctx context.Context, lister SessionCheckLister, in idlechecker.SessionCheckListInput) (query.Result[idlechecker.SessionCheck], error) {
	res, err := lister.ListSessionChecks(ctx, in)
	if err != nil {
		return query.Result[idlechecker.SessionCheck]{}, err
	}
	for _, f := range res.Failed {
		return query.Result[idlechecker.SessionCheck]{}, f.Err
	}
	out := query.Result[idlechecker.SessionCheck]{Items: []idlechecker.SessionCheck{}}
	for _, l := range res.Successes {
		out.Total = l.Page.Total
		out.Items = append(out.Items, l.Page.Items...)
	}
	return out, nil
}
