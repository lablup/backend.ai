package resolver

import (
	"context"
	"sync"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// sessionLoaders read the kernel groups and the current kernels of the sessions that the
// fields of one batch ask for, in one read each. They keep no cache, so a later request reads
// again.
type sessionLoaders struct {
	once    sync.Once
	groups  *dataloadgen.Loader[uuid.UUID, []session.KernelGroup]
	kernels *dataloadgen.Loader[uuid.UUID, []session.Kernel]
}

// sessionLoadersOf returns the loaders, created on first use.
func (r *Resolver) sessionLoadersOf() *sessionLoaders {
	l := &r.nested
	l.once.Do(func() {
		wait := r.Options.NodeWait
		if wait <= 0 {
			wait = DefaultNodeWait
		}
		opts := []dataloadgen.Option{dataloadgen.WithWait(wait), dataloadgen.WithBatchCapacity(domain.MaxBulkItems), dataloadgen.WithoutCache()}
		l.groups = dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([][]session.KernelGroup, []error) {
			return loadNested(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelGroupList], error) {
				return ops.KernelGroupsOf(ctx, ids)
			}, func(l session.KernelGroupList) (entity.SessionID, []session.KernelGroup) {
				return l.SessionID, l.Groups
			})
		}, opts...)
		l.kernels = dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([][]session.Kernel, []error) {
			return loadNested(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelList], error) {
				return ops.CurrentKernelsOf(ctx, ids)
			}, func(l session.KernelList) (entity.SessionID, []session.Kernel) { return l.SessionID, l.Kernels })
		}, opts...)
	})
	return l
}

// loadNested is the batch function of a loader: one read for all the keys.
func loadNested[L, T any](ctx context.Context, r *Resolver, keys []uuid.UUID,
	read func(context.Context, sessionapi.Ops, []entity.SessionID) (query.Partial[entity.SessionID, L], error),
	split func(L) (entity.SessionID, []T),
) ([][]T, []error) {
	out := make([][]T, len(keys))
	errs := make([]error, len(keys))
	fail := func(err error) ([][]T, []error) {
		for i := range errs {
			errs[i] = err
		}
		return out, errs
	}
	ops, err := r.sessions()
	if err != nil {
		return fail(err)
	}
	ids := make([]entity.SessionID, len(keys))
	for i, k := range keys {
		ids[i] = sessionID(k)
	}
	res, err := read(ctx, ops, ids)
	if err != nil {
		return fail(err)
	}
	found := make(map[entity.SessionID][]T, len(res.Successes))
	for _, l := range res.Successes {
		id, v := split(l)
		found[id] = v
	}
	failed := make(map[entity.SessionID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID] = f.Err
	}
	for i, id := range ids {
		if err, ok := failed[id]; ok {
			errs[i] = err
			continue
		}
		out[i] = found[id]
	}
	return out, errs
}
