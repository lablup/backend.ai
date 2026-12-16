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
//
// They differ from the listLoader of the foundation: the key is the parent session alone, the
// loader reads every kernel group or kernel of the parents with one KernelGroupsOf or KernelsOf
// (the rows of a session are few), and the arguments of the field (filter, order, page) apply in
// memory to the list of the parent (`session.SelectKernelGroups`, `session.SelectKernels`).
//
// The session row, its detail, its network, its replica and its resource allocations are read the
// same way, by session id, so a field of a list of sessions (the project, the domain, the user,
// the session group and the others) reads once for all the sessions of the request.
type sessionLoaders struct {
	groups      *dataloadgen.Loader[uuid.UUID, []session.KernelGroup]
	kernels     *dataloadgen.Loader[uuid.UUID, []session.Kernel]
	rows        *dataloadgen.Loader[uuid.UUID, session.Session]
	details     *dataloadgen.Loader[uuid.UUID, session.Detail]
	networks    *dataloadgen.Loader[uuid.UUID, *session.Network]
	replicas    *dataloadgen.Loader[uuid.UUID, *session.Replica]
	allocations *dataloadgen.Loader[uuid.UUID, []session.Allocation]
}

func newSessionLoaders(r *Resolver, opts ...dataloadgen.Option) *sessionLoaders {
	return &sessionLoaders{
		groups: dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([][]session.KernelGroup, []error) {
			return loadNested(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelGroupList], error) {
				return ops.KernelGroupsOf(ctx, ids)
			}, func(l session.KernelGroupList) (entity.SessionID, []session.KernelGroup) {
				return l.SessionID, l.Groups
			})
		}, opts...),
		kernels: dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([][]session.Kernel, []error) {
			return loadNested(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelList], error) {
				return ops.KernelsOf(ctx, ids)
			}, func(l session.KernelList) (entity.SessionID, []session.Kernel) { return l.SessionID, l.Kernels })
		}, opts...),
		rows: dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([]session.Session, []error) {
			return loadEach(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Session], error) {
				return ops.BulkGet(ctx, ids)
			}, func(s session.Session) (entity.SessionID, session.Session) { return s.ID, s })
		}, opts...),
		details: dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([]session.Detail, []error) {
			return loadEach(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Detail], error) {
				return ops.Details(ctx, ids)
			}, func(d session.Detail) (entity.SessionID, session.Detail) { return d.SessionID, d })
		}, opts...),
		networks: dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([]*session.Network, []error) {
			return loadEach(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.NetworkOf], error) {
				return ops.NetworksOf(ctx, ids)
			}, func(l session.NetworkOf) (entity.SessionID, *session.Network) { return l.SessionID, l.Network })
		}, opts...),
		replicas: dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([]*session.Replica, []error) {
			return loadEach(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.ReplicaOf], error) {
				return ops.ReplicasOf(ctx, ids)
			}, func(l session.ReplicaOf) (entity.SessionID, *session.Replica) { return l.SessionID, l.Replica })
		}, opts...),
		allocations: dataloadgen.NewLoader(func(ctx context.Context, keys []uuid.UUID) ([][]session.Allocation, []error) {
			return loadNested(ctx, r, keys, func(ctx context.Context, ops sessionapi.Ops, ids []entity.SessionID) (query.Partial[entity.SessionID, session.AllocationList], error) {
				return ops.AllocationsOf(ctx, ids)
			}, func(l session.AllocationList) (entity.SessionID, []session.Allocation) {
				return l.SessionID, l.Allocations
			})
		}, opts...),
	}
}

// loadEach is the batch function of a loader whose answer for a session is one value: one read
// for all the keys. A session the read failed for has its error.
func loadEach[L, T any](ctx context.Context, r *Resolver, keys []uuid.UUID,
	read func(context.Context, sessionapi.Ops, []entity.SessionID) (query.Partial[entity.SessionID, L], error),
	split func(L) (entity.SessionID, T),
) ([]T, []error) {
	out, errs := loadNested(ctx, r, keys, read, func(l L) (entity.SessionID, []T) {
		id, v := split(l)
		return id, []T{v}
	})
	vals := make([]T, len(keys))
	for i, v := range out {
		if len(v) > 0 {
			vals[i] = v[0]
		}
	}
	return vals, errs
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

// sessionNodeBatch is the batch function of the Session node loader: one BulkGet and one read of
// the details for all the keys. A session that is missing or unreadable, one whose details
// failed to read, and a key that is not of a row, is a nil node and no error.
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
	details, err := ops.Details(ctx, successIDs(got.Successes))
	if err != nil {
		return nil, []error{err}
	}
	allocations := make(map[entity.SessionID]session.Detail, len(details.Successes))
	for _, d := range details.Successes {
		allocations[d.SessionID] = d
	}
	found := make(map[uuid.UUID]*gen.Session, len(got.Successes))
	for _, s := range got.Successes {
		if d, ok := allocations[s.ID]; ok {
			found[s.ID.UUID()] = sessionNode(s, d.Allocation)
		}
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// kernelNodeBatch is the batch function of the Kernel node loader: one bulk get under the READ
// of the session of each kernel. A kernel that is missing or unreadable, and a key that is not of a
// row, is a nil node and no error.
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
	got, err := ops.BulkGetKernels(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Kernel, len(got.Successes))
	for _, k := range got.Successes {
		found[k.ID.UUID()] = kernelNode(k)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// kernelGroupNodeBatch is the batch function of the KernelGroup node loader, as kernelNodeBatch.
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
	got, err := ops.BulkGetKernelGroups(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.KernelGroup, len(got.Successes))
	for _, g := range got.Successes {
		found[g.ID.UUID()] = kernelGroupNode(g)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// sessionOf reads the session a kernel or a kernel group refers to through the Session node
// loader. A session the caller cannot read is nil.
func (r *Resolver) sessionOf(ctx context.Context, id uuid.UUID) (*gen.Session, error) {
	n, err := r.loadersOf(ctx).nodes[sessionTypeName].Load(ctx, nodeKey{First: id})
	if err != nil || n == nil {
		return nil, err
	}
	s, _ := n.(*gen.Session)
	return s, nil
}

func successIDs(ss []session.Session) []entity.SessionID {
	ids := make([]entity.SessionID, len(ss))
	for i, s := range ss {
		ids[i] = s.ID
	}
	return ids
}
