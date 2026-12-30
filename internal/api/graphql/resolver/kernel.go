package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/kernelapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

const (
	kernelTypeName      = "Kernel"
	kernelGroupTypeName = "KernelGroup"
)

func kernelGroupNode(g session.KernelGroup) *gen.KernelGroup {
	out := &gen.KernelGroup{
		ID:               compat.EncodeRelayID(kernelGroupTypeName, g.ID.UUID()),
		FieldID:          g.ID.UUID(),
		SessionID:        g.SessionID.UUID(),
		Role:             g.Role,
		ReplicaCount:     int(g.ReplicaCount),
		ImageName:        g.ImageName,
		Architecture:     g.Architecture,
		StartupCommand:   g.StartupCommand,
		RunsImageCommand: g.RunsImageCommand,
		BootstrapScript:  g.BootstrapScript,
		PreopenPorts:     make([]int, len(g.PreopenPorts)),
		CudaDevices:      int(g.CudaDevices),
		CreatedAt:        g.CreatedAt,
	}
	if g.DeviceModelID != nil {
		id := g.DeviceModelID.UUID()
		out.DeviceModelID = &id
	}
	for i, p := range g.PreopenPorts {
		out.PreopenPorts[i] = int(p)
	}
	if g.ImageID != nil {
		id := g.ImageID.UUID()
		out.ImageID = &id
	}
	if g.Shmem != nil {
		out.Shmem = &gen.BinarySizeInfo{Expr: session.SizeBytes(*g.Shmem), Display: session.FormatSize(*g.Shmem)}
	}
	return out
}

func kernelNode(k session.Kernel) *gen.Kernel {
	out := &gen.Kernel{
		ID:              compat.EncodeRelayID(kernelTypeName, k.ID.UUID()),
		FieldID:         k.ID.UUID(),
		SessionID:       k.SessionID.UUID(),
		KernelGroupID:   k.KernelGroupID.UUID(),
		ClusterRole:     k.ClusterRole,
		ClusterIdx:      int(k.ClusterIdx),
		LocalRank:       int(k.LocalRank),
		ClusterHostname: k.ClusterHostname,
		State:           gen.KernelState(strings.ToUpper(k.State)),
		StateChangedAt:  k.StateChangedAt,
		Result:          gen.SessionResult(strings.ToUpper(string(k.Result))),
		StartedAt:       k.StartedAt,
		TerminatedAt:    k.TerminatedAt,
		CreatedAt:       k.CreatedAt,
		UpdatedAt:       k.UpdatedAt,
	}
	if k.ExitCode != nil {
		c := int(*k.ExitCode)
		out.ExitCode = &c
	}
	return out
}

// kernelGroupsOf reads the kernel groups of a session through the loader.
func (r *Resolver) kernelGroupsOf(ctx context.Context, id uuid.UUID) ([]session.KernelGroup, error) {
	return r.loadersOf(ctx).sessions.groups.Load(ctx, id)
}

// kernelsOf reads the current kernels of a session through the loader.
func (r *Resolver) kernelsOf(ctx context.Context, id uuid.UUID) ([]session.Kernel, error) {
	return r.loadersOf(ctx).sessions.kernels.Load(ctx, id)
}

func kernelGroupQuery(filter *gen.KernelGroupFilter, orderBy []*gen.KernelGroupOrderBy, limit, offset *int) (session.KernelGroupQuery, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return session.KernelGroupQuery{}, err
	}
	q := session.KernelGroupQuery{Page: page}
	if filter != nil {
		q.Filter = session.KernelGroupFilter{
			ID: uuidFilter(filter.FieldID), ImageID: uuidFilter(filter.ImageID), CreatedAt: timeFilter(filter.CreatedAt),
		}
		q.Filter.Role = stringFilter(filter.Role)
	}
	for _, o := range orderBy {
		if o.Role != nil {
			q.Order = append(q.Order, query.Order[session.KernelGroupOrderField]{Field: session.KernelGroupOrderRole, Direction: orderDirection(*o.Role)})
		}
		if o.CreatedAt != nil {
			q.Order = append(q.Order, query.Order[session.KernelGroupOrderField]{Field: session.KernelGroupOrderCreatedAt, Direction: orderDirection(*o.CreatedAt)})
		}
	}
	return q, nil
}

func kernelQuery(filter *gen.KernelFilter, orderBy []*gen.KernelOrderBy, limit, offset *int) (session.KernelQuery, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return session.KernelQuery{}, err
	}
	q := session.KernelQuery{Page: page}
	if filter != nil {
		q.Filter = session.KernelFilter{
			ID: uuidFilter(filter.FieldID), SessionID: uuidFilter(filter.SessionID), KernelGroupID: uuidFilter(filter.KernelGroupID), AgentID: uuidFilter(filter.AgentID),
			CreatedAt: timeFilter(filter.CreatedAt), StartedAt: timeFilter(filter.StartedAt),
			TerminatedAt: timeFilter(filter.TerminatedAt),
		}
		if s := filter.State; s != nil {
			q.Filter.State = enumFilter[gen.KernelState, string](s.Equals, s.NotEquals, s.In, s.NotIn)
		}
		if s := filter.Result; s != nil {
			q.Filter.Result = enumFilter[gen.SessionResult, session.Result](s.Equals, s.NotEquals, s.In, s.NotIn)
		}
	}
	add := func(d *gen.OrderDirection, f session.KernelOrderField) {
		if d != nil {
			q.Order = append(q.Order, query.Order[session.KernelOrderField]{Field: f, Direction: orderDirection(*d)})
		}
	}
	for _, o := range orderBy {
		add(o.CreatedAt, session.KernelOrderCreatedAt)
		add(o.TerminatedAt, session.KernelOrderTerminatedAt)
		add(o.StateChangedAt, session.KernelOrderStateChangedAt)
		add(o.ClusterIdx, session.KernelOrderClusterIdx)
	}
	return q, nil
}

func kernelGroupPage(res query.Result[session.KernelGroup]) *gen.KernelGroupPage {
	out := &gen.KernelGroupPage{Items: make([]*gen.KernelGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, g := range res.Items {
		out.Items = append(out.Items, kernelGroupNode(g))
	}
	return out
}

func kernelPage(res query.Result[session.Kernel]) *gen.KernelPage {
	out := &gen.KernelPage{Items: make([]*gen.Kernel, 0, len(res.Items)), TotalCount: res.Total}
	for _, k := range res.Items {
		out.Items = append(out.Items, kernelNode(k))
	}
	return out
}

// kernelResolvers is the part of the Resolver the Kernel resolvers read: the Ops of the kernel
// search. The get of a kernel and the kernels under a session are read through the session Ops.
type kernelResolvers struct {
	Kernels kernelapi.Ops
}

// UseKernels sets the Ops of the kernel search.
func (r *Resolver) UseKernels(ops kernelapi.Ops) { r.Kernels = ops }

func (*kernelResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[kernelTypeName] = dataloadgen.NewLoader(r.kernelNodeBatch, opts...)
	nodes[kernelDeviceTypeName] = dataloadgen.NewLoader(r.kernelDeviceNodes, opts...)
}
