package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// sessionLoaders read the kernel groups and the current kernels of the sessions that the
// fields of one request ask for, in one read each. They live as long as the request, so the
// reads of other requests (other users) never share a batch.
type sessionLoaders struct {
	groups  *dataloadgen.Loader[uuid.UUID, []session.KernelGroup]
	kernels *dataloadgen.Loader[uuid.UUID, []session.Kernel]
	// nodes reads the session a kernel or a kernel group refers to.
	nodes *dataloadgen.Loader[uuid.UUID, *gen.Session]
}

func newSessionLoaders(r *Resolver, opts ...dataloadgen.Option) *sessionLoaders {
	return &sessionLoaders{
		nodes: dataloadgen.NewLoader(r.sessionsByID, opts...),
		groups: dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([][]session.KernelGroup, []error) {
			return loadNested(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelGroupList], error) {
				return ops.KernelGroupsOf(ctx, ids)
			}, func(l session.KernelGroupList) (entity.SessionID, []session.KernelGroup) {
				return l.SessionID, l.Groups
			})
		}, opts...),
		kernels: dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([][]session.Kernel, []error) {
			return loadNested(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelList], error) {
				return ops.CurrentKernelsOf(ctx, ids)
			}, func(l session.KernelList) (entity.SessionID, []session.Kernel) { return l.SessionID, l.Kernels })
		}, opts...),
	}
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

// sessionsByID is the batch function of the session reference: one BulkGet and one read of the
// details for all the keys. A session the caller cannot read is the error of its key.
func (r *Resolver) sessionsByID(ctx context.Context, keys []uuid.UUID) ([]*gen.Session, []error) {
	out := make([]*gen.Session, len(keys))
	errs := make([]error, len(keys))
	fail := func(err error) ([]*gen.Session, []error) {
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
	got, err := ops.BulkGet(ctx, ids)
	if err != nil {
		return fail(err)
	}
	nodes, err := r.sessionNodes(ctx, ops, got.Successes)
	if err != nil {
		return fail(err)
	}
	found := make(map[entity.SessionID]*gen.Session, len(nodes))
	for i, s := range got.Successes {
		found[s.ID] = nodes[i]
	}
	failed := make(map[entity.SessionID]error, len(got.Failed))
	for _, f := range got.Failed {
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

// sessionNodeBatch is the batch function of the Session node loader. A session that is missing
// or unreadable, and a key that is not of a row, is a nil node and no error.
func (r *Resolver) sessionNodeBatch(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	ops, err := r.sessions()
	if err != nil {
		return nil, []error{err}
	}
	var want []entity.SessionID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, sessionID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	got, err := ops.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	nodes, err := r.sessionNodes(ctx, ops, got.Successes)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Session, len(nodes))
	for i, s := range got.Successes {
		found[s.ID.UUID()] = nodes[i]
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// kernelNodeBatch is the batch function of the Kernel node loader, as sessionNodeBatch.
func (r *Resolver) kernelNodeBatch(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	ops, err := r.sessions()
	if err != nil {
		return nil, []error{err}
	}
	var want []entity.KernelID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, entity.NewFieldID[entity.KernelKind](k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	got, err := ops.KernelsByID(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Kernel, len(got))
	for _, k := range got {
		found[k.ID.UUID()] = kernelNode(k)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// kernelGroupNodeBatch is the batch function of the KernelGroup node loader, as sessionNodeBatch.
func (r *Resolver) kernelGroupNodeBatch(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	ops, err := r.sessions()
	if err != nil {
		return nil, []error{err}
	}
	var want []entity.KernelGroupID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, entity.NewFieldID[entity.KernelGroupKind](k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	got, err := ops.KernelGroupsByID(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.KernelGroup, len(got))
	for _, g := range got {
		found[g.ID.UUID()] = kernelGroupNode(g)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}
