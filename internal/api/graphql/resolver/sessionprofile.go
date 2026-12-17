package resolver

import (
	"context"
	"encoding/json"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/sessionprofileapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
)

// sessionProfileTypeName is the GraphQL type name of a session profile, the type name of its
// Relay id.
const sessionProfileTypeName = "SessionProfile"

// sessionProfileResolvers is the part of the Resolver the SessionProfile resolvers read: its
// Ops field and, in addNodeLoaders, its node loader.
type sessionProfileResolvers struct {
	// SessionProfiles runs the operations of the session profile.
	SessionProfiles sessionprofileapi.Ops
}

// UseSessionProfiles sets the operations of the session profile.
func (r *Resolver) UseSessionProfiles(ops sessionprofileapi.Ops) { r.SessionProfiles = ops }

func (*sessionProfileResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[sessionProfileTypeName] = dataloadgen.NewLoader(r.sessionProfileNodes, opts...)
}

func sessionProfileID(id uuid.UUID) entity.SessionProfileID {
	return entity.NewID[entity.SessionProfileKind](id)
}

// sessionProfileNodes is the batch function of the SessionProfile loader: one bulk get of the
// profiles of keys, one node per key. A profile that is missing or unreadable is a nil node and
// no error.
func (r *Resolver) sessionProfileNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.SessionProfileID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, sessionProfileID(k.First))
		}
	}
	if len(want) == 0 || r.SessionProfiles == nil {
		return out, nil
	}
	res, err := r.SessionProfiles.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.SessionProfile, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = sessionProfileNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

func sessionProfileClusterMode(m sessionprofile.ClusterMode) gen.ClusterMode {
	switch m {
	case sessionprofile.MultiNode:
		return gen.ClusterModeMultiNode
	case sessionprofile.SingleNode:
		return gen.ClusterModeSingleNode
	}
	return gen.ClusterMode(graphQLEnum(string(m)))
}

func sessionProfileClusterModeValue(m gen.ClusterMode) sessionprofile.ClusterMode {
	switch m {
	case gen.ClusterModeMultiNode:
		return sessionprofile.MultiNode
	case gen.ClusterModeSingleNode:
		return sessionprofile.SingleNode
	}
	return sessionprofile.ClusterMode(databaseEnum(string(m)))
}

func mountPermissionNode(p sessionprofile.MountPermission) gen.VFolderMountPermission {
	switch p {
	case sessionprofile.MountReadOnly:
		return gen.VFolderMountPermissionReadOnly
	case sessionprofile.MountReadWrite:
		return gen.VFolderMountPermissionReadWrite
	case sessionprofile.MountNone:
		return gen.VFolderMountPermissionNone
	}
	return gen.VFolderMountPermission(graphQLEnum(string(p)))
}

func mountPermissionValue(p gen.VFolderMountPermission) sessionprofile.MountPermission {
	switch p {
	case gen.VFolderMountPermissionReadOnly:
		return sessionprofile.MountReadOnly
	case gen.VFolderMountPermissionReadWrite:
		return sessionprofile.MountReadWrite
	case gen.VFolderMountPermissionNone:
		return sessionprofile.MountNone
	}
	return sessionprofile.MountPermission(databaseEnum(string(p)))
}

func sessionProfileNode(p sessionprofile.Profile) *gen.SessionProfile {
	k := p.Kernel
	kernel := &gen.SessionProfileKernel{
		ImageID: k.ImageID, SharedMemory: k.SharedMemory, Environ: json.RawMessage(k.Environ),
		StartupCommand: k.StartupCommand, BootstrapScript: k.BootstrapScript, BatchTimeoutSeconds: k.BatchTimeoutSeconds,
		Resources: make([]*gen.ResourceSlotQuantity, len(k.Resources)),
		Mounts:    make([]*gen.SessionProfileMount, len(k.Mounts)),
	}
	for i, s := range k.Resources {
		kernel.Resources[i] = &gen.ResourceSlotQuantity{SlotName: s.SlotName, Quantity: scalar.Decimal(s.Quantity)}
	}
	for i, m := range k.Mounts {
		kernel.Mounts[i] = &gen.SessionProfileMount{VfolderID: m.VFolderID, MountDestination: m.MountDestination, Subpath: m.Subpath}
		if m.MountPermission != nil {
			v := mountPermissionNode(*m.MountPermission)
			kernel.Mounts[i].MountPermission = &v
		}
	}
	out := &gen.SessionProfile{
		ID: compat.EncodeID(sessionProfileTypeName, p.ID), EntityID: p.ID.UUID(), Name: p.Name,
		ContainerUID: p.ContainerUID, ContainerMainGid: p.ContainerMainGID, SupplementaryGids: p.SupplementaryGIDs,
		UseSudo: p.UseSudo, Kernel: kernel, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	if out.SupplementaryGids == nil {
		out.SupplementaryGids = []int{}
	}
	if p.ClusterMode != nil {
		m := sessionProfileClusterMode(*p.ClusterMode)
		out.ClusterMode = &m
	}
	if p.InterpolationDelimiters != nil {
		out.InterpolationDelimiters = make([]*gen.ServiceArgumentInterpolationDelimiter, len(p.InterpolationDelimiters))
		for i, d := range p.InterpolationDelimiters {
			out.InterpolationDelimiters[i] = &gen.ServiceArgumentInterpolationDelimiter{Start: d.Start, End: d.End}
		}
	}
	return out
}

// omittedPatch converts a nullable input that may be left out: a field left out is omitted, a
// null clears and a value sets.
func omittedPatch[T any](o graphql.Omittable[*T]) patch.Value[T] {
	v, ok := o.ValueOK()
	switch {
	case !ok:
		return patch.Omit[T]()
	case v == nil:
		return patch.Null[T]()
	}
	return patch.Set(*v)
}

func sessionProfileDelimiters(in []*gen.ServiceArgumentInterpolationDelimiterInput) []sessionprofile.Delimiter {
	out := make([]sessionprofile.Delimiter, len(in))
	for i, d := range in {
		out[i] = sessionprofile.Delimiter{Start: d.Start, End: d.End}
	}
	return out
}

func sessionProfileSlots(in []*gen.ResourceSlotQuantityInput) []sessionprofile.Slot {
	out := make([]sessionprofile.Slot, len(in))
	for i, s := range in {
		out[i] = sessionprofile.Slot{SlotName: s.SlotName, Quantity: string(s.Quantity)}
	}
	return out
}

func sessionProfileMounts(in []*gen.SessionProfileMountInput) []sessionprofile.Mount {
	out := make([]sessionprofile.Mount, len(in))
	for i, m := range in {
		out[i] = sessionprofile.Mount{VFolderID: m.VfolderID, MountDestination: m.MountDestination, Subpath: m.Subpath}
		if m.MountPermission != nil {
			p := mountPermissionValue(*m.MountPermission)
			out[i].MountPermission = &p
		}
	}
	return out
}

func sessionProfileEnviron(op errcode.Operation, v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, sessionprofileapi.InvalidInput(op, "environ is not valid JSON")
	}
	return raw, nil
}

func sessionProfileCreateInput(in gen.CreateSessionProfileInput) (sessionprofile.CreateInput, error) {
	out := sessionprofile.CreateInput{
		Name: in.Name, ContainerUID: in.ContainerUID, ContainerMainGID: in.ContainerMainGid,
		SupplementaryGIDs: in.SupplementaryGids, UseSudo: in.UseSudo,
	}
	if in.ClusterMode != nil {
		m := sessionProfileClusterModeValue(*in.ClusterMode)
		out.ClusterMode = &m
	}
	if in.InterpolationDelimiters != nil {
		out.InterpolationDelimiters = sessionProfileDelimiters(in.InterpolationDelimiters)
	}
	if k := in.Kernel; k != nil {
		out.Kernel = sessionprofile.KernelInput{
			ImageID: k.ImageID, SharedMemory: k.SharedMemory, StartupCommand: k.StartupCommand,
			BootstrapScript: k.BootstrapScript, BatchTimeoutSeconds: k.BatchTimeoutSeconds,
			Resources: sessionProfileSlots(k.Resources), Mounts: sessionProfileMounts(k.Mounts),
		}
		if k.Environ != nil {
			raw, err := sessionProfileEnviron(errcode.Create, k.Environ)
			if err != nil {
				return out, err
			}
			out.Kernel.Environ = raw
		}
	}
	return out, nil
}

// sessionProfileUpdateInput converts an update input: a field left out is omitted, a null
// clears, and a list that is sent replaces the stored list.
func sessionProfileUpdateInput(in gen.UpdateSessionProfileInput) (sessionprofile.UpdateInput, error) {
	out := sessionprofile.UpdateInput{
		Name: in.Name, ContainerUID: omittedPatch(in.ContainerUID), ContainerMainGID: omittedPatch(in.ContainerMainGid),
		UseSudo: omittedPatch(in.UseSudo),
	}
	if in.SupplementaryGids != nil {
		out.SupplementaryGIDs = &in.SupplementaryGids
	}
	if c, ok := in.ClusterMode.ValueOK(); ok {
		out.ClusterMode = patch.Null[sessionprofile.ClusterMode]()
		if c != nil {
			out.ClusterMode = patch.Set(sessionProfileClusterModeValue(*c))
		}
	}
	if d, ok := in.InterpolationDelimiters.ValueOK(); ok {
		out.InterpolationDelimiters = patch.Null[[]sessionprofile.Delimiter]()
		if d != nil {
			out.InterpolationDelimiters = patch.Set(sessionProfileDelimiters(d))
		}
	}
	if k := in.Kernel; k != nil {
		out.Kernel = &sessionprofile.KernelUpdate{
			ImageID: omittedPatch(k.ImageID), SharedMemory: omittedPatch(k.SharedMemory),
			StartupCommand: omittedPatch(k.StartupCommand), BootstrapScript: omittedPatch(k.BootstrapScript),
			BatchTimeoutSeconds: omittedPatch(k.BatchTimeoutSeconds),
		}
		if k.Resources != nil {
			s := sessionProfileSlots(k.Resources)
			out.Kernel.Resources = &s
		}
		if k.Mounts != nil {
			m := sessionProfileMounts(k.Mounts)
			out.Kernel.Mounts = &m
		}
		if k.Environ != nil {
			raw, err := sessionProfileEnviron(errcode.Update, k.Environ)
			if err != nil {
				return out, err
			}
			out.Kernel.Environ = &raw
		}
	}
	return out, nil
}

func sessionProfileOrders(keys []*gen.SessionProfileOrderBy) []query.Order[sessionprofile.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[sessionprofile.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[sessionprofile.OrderField]{Field: sessionprofile.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[sessionprofile.OrderField]{Field: sessionprofile.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

// sessionProfileFields are the conditions the filter of the global search and that of the
// scoped search share.
type sessionProfileFields struct {
	entityID     *gen.UUIDFilter
	name         *gen.StringFilter
	containerUID *gen.IntFilter
	useSudo      *bool
	createdAt    *gen.DateTimeFilter
	labels       *gen.EntityLabelRelationFilter
}

func (f sessionProfileFields) filter() sessionprofile.Filter {
	return sessionprofile.Filter{
		EntityID: uuidFilter(f.entityID), Name: stringFilter(f.name), ContainerUID: intFilter(f.containerUID),
		UseSudo: f.useSudo, CreatedAt: timeFilter(f.createdAt), Labels: entityLabelRelationFilter(f.labels),
	}
}

func adminSessionProfileFilter(f gen.AdminSessionProfileFilter) (sessionprofile.Filter, error) {
	out := sessionProfileFields{f.EntityID, f.Name, f.ContainerUID, f.UseSudo, f.CreatedAt, f.Labels}.filter()
	var err error
	if out.And, err = nestedAdminSessionProfileFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedAdminSessionProfileFilters(f.Or); err != nil {
		return out, err
	}
	if out.Not, err = nestedAdminSessionProfileFilters(f.Not); err != nil {
		return out, err
	}
	return out, nil
}

func nestedAdminSessionProfileFilters(list []*gen.AdminSessionProfileFilter) ([]sessionprofile.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]sessionprofile.Filter, len(list))
	for i, f := range list {
		c, err := adminSessionProfileFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func scopedSessionProfileFilter(f gen.ScopedSessionProfileFilter) (sessionprofile.Filter, error) {
	out := sessionProfileFields{f.EntityID, f.Name, f.ContainerUID, f.UseSudo, f.CreatedAt, f.Labels}.filter()
	var err error
	if out.And, err = nestedScopedSessionProfileFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedScopedSessionProfileFilters(f.Or); err != nil {
		return out, err
	}
	if out.Not, err = nestedScopedSessionProfileFilters(f.Not); err != nil {
		return out, err
	}
	return out, nil
}

func nestedScopedSessionProfileFilters(list []*gen.ScopedSessionProfileFilter) ([]sessionprofile.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]sessionprofile.Filter, len(list))
	for i, f := range list {
		c, err := scopedSessionProfileFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func sessionProfilePage(res query.Result[sessionprofile.Profile]) *gen.SessionProfilePage {
	out := &gen.SessionProfilePage{Items: make([]*gen.SessionProfile, 0, len(res.Items)), TotalCount: res.Total}
	for _, p := range res.Items {
		out.Items = append(out.Items, sessionProfileNode(p))
	}
	return out
}

func sessionProfileSearchInput(ctx context.Context, orderBy []*gen.SessionProfileOrderBy, limit, offset *int) (sessionprofile.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return sessionprofile.SearchInput{}, err
	}
	return sessionprofile.SearchInput{Order: sessionProfileOrders(orderBy), Page: page, Skip: pageSkip(ctx)}, nil
}

func sessionProfilePayload(res query.Partial[entity.SessionProfileID, sessionprofile.Profile]) *gen.PartialBulkSessionProfilePayload {
	out := &gen.PartialBulkSessionProfilePayload{
		Successes: make([]*gen.SessionProfile, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, sessionProfileNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: sessionprofileapi.FailureMessage(f.Err)})
	}
	return out
}
