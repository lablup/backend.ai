package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/vfolderautomountapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
)

// vFolderAutoMountResolvers is the part of the Resolver the VFolderAutoMount resolvers read: its
// Ops and its node loader.
type vFolderAutoMountResolvers struct {
	// VFolderAutoMounts runs the operations of the vfolder auto mount. It is set at the start of
	// the manager.
	VFolderAutoMounts vfolderautomountapi.Ops
}

// UseVFolderAutoMounts sets the Ops of the vfolder auto mount.
func (r *Resolver) UseVFolderAutoMounts(ops vfolderautomountapi.Ops) { r.VFolderAutoMounts = ops }

func (*vFolderAutoMountResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[vfolderAutoMountTypeName] = dataloadgen.NewLoader(r.vfolderAutoMountNodes, opts...)
}

// vfolderAutoMountTypeName is the GraphQL type name of an auto mount, the type name of its Relay id.
const vfolderAutoMountTypeName = "VFolderAutoMount"

func autoMountID(id uuid.UUID) entity.VFolderAutoMountID {
	return entity.NewID[entity.VFolderAutoMountKind](id)
}

func autoMountIDs(ids []uuid.UUID) []entity.VFolderAutoMountID {
	out := make([]entity.VFolderAutoMountID, len(ids))
	for i, id := range ids {
		out[i] = autoMountID(id)
	}
	return out
}

// permissionName converts a mount permission to its GraphQL enum value.
func permissionName(p vfolderautomount.MountPermission) gen.VFolderMountPermission {
	return gen.VFolderMountPermission(strings.ToUpper(p.Name()))
}

func autoMountNode(m vfolderautomount.AutoMount) *gen.VFolderAutoMount {
	return &gen.VFolderAutoMount{
		ID:               compat.EncodeID(vfolderAutoMountTypeName, m.ID),
		EntityID:         m.ID.UUID(),
		ProjectID:        uuidPtr(m.ProjectID),
		UserID:           uuidPtr(m.UserID),
		VfolderID:        m.VFolderID.UUID(),
		MountDestination: m.MountDestination,
		Subpath:          m.Subpath,
		MountPermission:  permissionName(m.MountPermission),
		State:            gen.VFolderAutoMountState(strings.ToUpper(string(m.State))),
		CreatedAt:        m.CreatedAt,
		UpdatedAt:        m.UpdatedAt,
		DeletedAt:        m.DeletedAt,
	}
}

func autoMountPayload(res query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount]) *gen.PartialBulkVFolderAutoMountPayload {
	out := &gen.PartialBulkVFolderAutoMountPayload{
		Successes: make([]*gen.VFolderAutoMount, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, m := range res.Successes {
		out.Successes = append(out.Successes, autoMountNode(m))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: vfolderautomountapi.FailureMessage(f.Err)})
	}
	return out
}

func autoMountPage(res query.Result[vfolderautomount.AutoMount]) *gen.VFolderAutoMountPage {
	out := &gen.VFolderAutoMountPage{Items: make([]*gen.VFolderAutoMount, 0, len(res.Items)), TotalCount: res.Total}
	for _, m := range res.Items {
		out.Items = append(out.Items, autoMountNode(m))
	}
	return out
}

func autoMountPermission(p gen.VFolderMountPermission, op errcode.Operation) (vfolderautomount.MountPermission, error) {
	v, ok := vfolderautomount.MountPermissionOf(string(p))
	if !ok {
		return "", vfolderautomountapi.InvalidInput(op, "mountPermission is READ_ONLY or READ_WRITE")
	}
	return v, nil
}

func autoMountCreateInput(in gen.CreateVFolderAutoMountInput) (vfolderautomount.CreateInput, error) {
	perm, err := autoMountPermission(in.MountPermission, errcode.Create)
	if err != nil {
		return vfolderautomount.CreateInput{}, err
	}
	return vfolderautomount.CreateInput{
		ProjectID:        idPtr[entity.ProjectKind](in.ProjectID),
		UserID:           idPtr[entity.UserKind](in.UserID),
		VFolderID:        entity.NewID[entity.VFolderKind](in.VfolderID),
		MountDestination: in.MountDestination,
		Subpath:          in.Subpath,
		MountPermission:  perm,
	}, nil
}

func autoMountUpdateInput(in gen.UpdateVFolderAutoMountInput) (vfolderautomount.UpdateInput, error) {
	out := vfolderautomount.UpdateInput{MountDestination: setOf(in.MountDestination), Subpath: setOf(in.Subpath)}
	if in.MountPermission != nil {
		perm, err := autoMountPermission(*in.MountPermission, errcode.Update)
		if err != nil {
			return vfolderautomount.UpdateInput{}, err
		}
		out.MountPermission = patch.Set(perm)
	}
	return out, nil
}

func autoMountOrders(keys []*gen.VFolderAutoMountOrderBy) []query.Order[vfolderautomount.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[vfolderautomount.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[vfolderautomount.OrderField]{Field: vfolderautomount.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[vfolderautomount.OrderField]{Field: vfolderautomount.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.DeletedAt != nil:
			out = append(out, query.Order[vfolderautomount.OrderField]{Field: vfolderautomount.OrderDeletedAt, Direction: orderDirection(*k.DeletedAt)})
		case k.MountDestination != nil:
			out = append(out, query.Order[vfolderautomount.OrderField]{Field: vfolderautomount.OrderMountDestination, Direction: orderDirection(*k.MountDestination)})
		}
	}
	return out
}

// autoMountBaseFilter converts the fields of the entity.
func autoMountBaseFilter(f gen.VFolderAutoMountFilter) (vfolderautomount.Filter, error) {
	var out vfolderautomount.Filter
	out.EntityID, out.ProjectID = uuidFilter(f.EntityID), uuidFilter(f.ProjectID)
	out.UserID, out.VFolderID = uuidFilter(f.UserID), uuidFilter(f.VfolderID)
	out.MountDestination = stringFilter(f.MountDestination)
	if s := f.MountPermission; s != nil {
		perm, err := autoMountPermissionFilter(enumFilter[gen.VFolderMountPermission, vfolderautomount.MountPermission](s.Equals, s.NotEquals, s.In, s.NotIn))
		if err != nil {
			return out, err
		}
		out.MountPermission = perm
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.VFolderAutoMountState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.CreatedAt, out.UpdatedAt, out.DeletedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt), timeFilter(f.DeletedAt)
	return out, nil
}

// autoMountPermissionFilter checks the values of a filter on the mount permission: only
// READ_ONLY and READ_WRITE are values of an auto mount, and the filter holds ro and rw after.
func autoMountPermissionFilter(f *query.EnumFilter[vfolderautomount.MountPermission]) (*query.EnumFilter[vfolderautomount.MountPermission], error) {
	var err error
	conv := func(p vfolderautomount.MountPermission) vfolderautomount.MountPermission {
		v, ok := vfolderautomount.MountPermissionOf(string(p))
		if !ok && err == nil {
			err = vfolderautomountapi.InvalidFilter("mountPermission is READ_ONLY or READ_WRITE")
		}
		return v
	}
	one := func(p *vfolderautomount.MountPermission) *vfolderautomount.MountPermission {
		if p == nil {
			return nil
		}
		v := conv(*p)
		return &v
	}
	f.Equals, f.NotEquals = one(f.Equals), one(f.NotEquals)
	for i := range f.In {
		f.In[i] = conv(f.In[i])
	}
	for i := range f.NotIn {
		f.NotIn[i] = conv(f.NotIn[i])
	}
	return f, err
}

func autoMountScopedFilter(f gen.ScopedVFolderAutoMountFilter) (vfolderautomount.Filter, error) {
	out, err := autoMountBaseFilter(gen.VFolderAutoMountFilter{
		EntityID: f.EntityID, ProjectID: f.ProjectID, UserID: f.UserID, VfolderID: f.VfolderID,
		MountDestination: f.MountDestination, MountPermission: f.MountPermission, State: f.State,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, DeletedAt: f.DeletedAt,
	})
	if err != nil {
		return out, err
	}
	out.Labels = entityLabelRelationFilter(f.Labels)
	if out.And, err = autoMountNestedScoped(f.And); err != nil {
		return out, err
	}
	if out.Or, err = autoMountNestedScoped(f.Or); err != nil {
		return out, err
	}
	out.Not, err = autoMountNestedScoped(f.Not)
	return out, err
}

func autoMountNestedScoped(list []*gen.ScopedVFolderAutoMountFilter) ([]vfolderautomount.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]vfolderautomount.Filter, len(list))
	for i, f := range list {
		c, err := autoMountScopedFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func autoMountAdminFilter(f gen.AdminVFolderAutoMountFilter) (vfolderautomount.Filter, error) {
	out, err := autoMountBaseFilter(gen.VFolderAutoMountFilter{
		EntityID: f.EntityID, ProjectID: f.ProjectID, UserID: f.UserID, VfolderID: f.VfolderID,
		MountDestination: f.MountDestination, MountPermission: f.MountPermission, State: f.State,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, DeletedAt: f.DeletedAt,
	})
	if err != nil {
		return out, err
	}
	out.Labels = entityLabelRelationFilter(f.Labels)
	if out.And, err = autoMountNestedAdmin(f.And); err != nil {
		return out, err
	}
	if out.Or, err = autoMountNestedAdmin(f.Or); err != nil {
		return out, err
	}
	out.Not, err = autoMountNestedAdmin(f.Not)
	return out, err
}

func autoMountNestedAdmin(list []*gen.AdminVFolderAutoMountFilter) ([]vfolderautomount.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]vfolderautomount.Filter, len(list))
	for i, f := range list {
		c, err := autoMountAdminFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// autoMountsOf lists the auto mounts of one project, user or vfolder: the list field under a
// parent. A parent the acting user may not read has an empty page, not Forbidden. It calls the
// store once for the field, as the field of a search is not batched.
func (r *Resolver) autoMountsOf(ctx context.Context, scope vfolderautomount.Scope, filter *gen.VFolderAutoMountFilter, orderBy []*gen.VFolderAutoMountOrderBy, limit, offset *int) (*gen.VFolderAutoMountPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := vfolderautomount.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		if in.Filter, err = autoMountBaseFilter(*filter); err != nil {
			return nil, err
		}
	}
	if orderBy != nil {
		in.Order = autoMountOrders(orderBy)
	}
	res, err := r.VFolderAutoMounts.ListUnder(ctx, scope, in)
	if err != nil {
		return nil, err
	}
	return autoMountPage(res), nil
}

// vfolderAutoMountNodes is the batch function of the VFolderAutoMount loader: it reads the auto
// mounts of keys in one bulk get and answers one node per key, in the order of keys. An auto
// mount that is missing or unreadable, and a key that is not of a row, is a nil node and no error.
func (r *Resolver) vfolderAutoMountNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.VFolderAutoMountID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, autoMountID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.VFolderAutoMounts.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.VFolderAutoMount, len(res.Successes))
	for _, m := range res.Successes {
		found[m.ID.UUID()] = autoMountNode(m)
	}
	for i, k := range keys {
		if m, ok := found[k.First]; ok && k.isRow() {
			out[i] = m
		}
	}
	return out, nil
}

// autoMountScopeOf converts the scope of the scoped search.
func autoMountScopeOf(s gen.VFolderAutoMountScope) vfolderautomount.Scope {
	var out vfolderautomount.Scope
	for _, id := range s.ProjectIds {
		out.Projects = append(out.Projects, projectID(id))
	}
	for _, id := range s.UserIds {
		out.Users = append(out.Users, userID(id))
	}
	for _, id := range s.VfolderIds {
		out.VFolders = append(out.VFolders, entity.NewID[entity.VFolderKind](id))
	}
	return out
}
