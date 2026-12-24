package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/vfolderapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// vFolderResolvers is the part of the Resolver the VFolder resolvers read: its Ops and its node
// loader.
type vFolderResolvers struct {
	// VFolders runs the operations of the vfolder. It is set at the start of the manager.
	VFolders vfolderapi.Ops
	// VFolderFileTokens issues the file token of a vfolder. It is set at the start of the manager.
	VFolderFileTokens vfolderapi.FileTokenOps
}

// UseVFolders sets the Ops of the vfolder.
func (r *Resolver) UseVFolders(ops vfolderapi.Ops) { r.VFolders = ops }

// UseVFolderFileTokens sets the operations that issue the file token of a vfolder.
func (r *Resolver) UseVFolderFileTokens(ops vfolderapi.FileTokenOps) { r.VFolderFileTokens = ops }

func (*vFolderResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[vfolderTypeName] = dataloadgen.NewLoader(r.vfolderNodes, opts...)
}

// vfolderTypeName is the GraphQL type name of a vfolder, the type name of its Relay id.
const vfolderTypeName = "VFolder"

func vfolderID(id uuid.UUID) entity.VFolderID { return entity.NewID[entity.VFolderKind](id) }

func vfolderIDs(ids []uuid.UUID) []entity.VFolderID {
	out := make([]entity.VFolderID, len(ids))
	for i, id := range ids {
		out[i] = vfolderID(id)
	}
	return out
}

// vfolderPermissionName converts a mount permission to its GraphQL enum value.
func vfolderPermissionName(p vfolder.MountPermission) gen.VFolderMountPermission {
	return gen.VFolderMountPermission(strings.ToUpper(p.Name()))
}

func vfolderPermissionBits(p rbac.Permission) []gen.PermissionBit {
	out := []gen.PermissionBit{}
	for _, b := range []struct {
		bit  rbac.Permission
		name gen.PermissionBit
	}{
		{rbac.PermissionRead, gen.PermissionBitRead}, {rbac.PermissionUpdate, gen.PermissionBitUpdate},
		{rbac.PermissionCreate, gen.PermissionBitCreate}, {rbac.PermissionSoftDelete, gen.PermissionBitSoftDelete},
		{rbac.PermissionHardDelete, gen.PermissionBitHardDelete},
	} {
		if p.Covers(b.bit) {
			out = append(out, b.name)
		}
	}
	return out
}

func vfolderNode(v vfolder.VFolder) *gen.VFolder {
	out := &gen.VFolder{
		ID:                     compat.EncodeID(vfolderTypeName, v.ID),
		EntityID:               v.ID.UUID(),
		Name:                   v.Name,
		UsageMode:              gen.VFolderUsageMode(strings.ToUpper(string(v.UsageMode))),
		Cloneable:              v.Cloneable,
		DefaultMountPermission: vfolderPermissionName(v.DefaultMountPermission),
		ProjectID:              v.ProjectID.UUID(),
		CreatorID:              uuidPtr(v.CreatorID),
		StorageVolumeID:        uuidPtr(v.StorageVolumeID),
		UnmanagedPath:          v.UnmanagedPath,
		QuotaScopeID:           v.QuotaScopeID,
		State:                  gen.VFolderState(strings.ToUpper(string(v.State))),
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
		DeletedAt:              v.DeletedAt,
		Permissions:            vfolderPermissionBits(v.Permissions),
		MountPermission:        vfolderPermissionName(v.MountPermission),
		OwnerUserEmail:         v.OwnerUserEmail,
		OwnerProjectName:       v.OwnerProjectName,
	}
	if v.OwnerProjectType != nil {
		t := projectKindName(project.Kind(*v.OwnerProjectType))
		out.OwnerProjectType = &t
	}
	if u := v.QuotaScopeUsage; u != nil {
		out.QuotaScopeUsage = &gen.VFolderQuotaScopeUsage{UsedBytes: u.UsedBytes, ComputedAt: u.ComputedAt}
	}
	if v.DesiredState != "" {
		d := gen.VFolderDesiredState(strings.ToUpper(string(v.DesiredState)))
		out.DesiredState = &d
	}
	return out
}

func vfolderPayload(res query.Partial[entity.VFolderID, vfolder.VFolder]) *gen.PartialBulkVFolderPayload {
	out := &gen.PartialBulkVFolderPayload{
		Successes: make([]*gen.VFolder, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, vfolderNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: vfolderapi.FailureMessage(f.Err)})
	}
	return out
}

func vfolderPage(res query.Result[vfolder.VFolder]) *gen.VFolderPage {
	out := &gen.VFolderPage{Items: make([]*gen.VFolder, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, vfolderNode(v))
	}
	return out
}

func vfolderPolicyNode(p vfolder.MountPolicy) *gen.VFolderMountPolicy {
	return &gen.VFolderMountPolicy{
		VfolderID:  p.VFolderID.UUID(),
		UserID:     p.UserID.UUID(),
		Permission: vfolderPermissionName(p.Permission),
		CreatedAt:  p.CreatedAt,
		UpdatedAt:  p.UpdatedAt,
	}
}

func mountPermissionOf(p gen.VFolderMountPermission, op errcode.Operation) (vfolder.MountPermission, error) {
	v, ok := vfolder.MountPermissionOf(string(p))
	if !ok {
		return "", vfolderapi.InvalidInput(op, "the permission is NONE, READ_ONLY or READ_WRITE")
	}
	return v, nil
}

func vfolderCreateInput(in gen.CreateVFolderInput) (vfolder.CreateInput, error) {
	out := vfolder.CreateInput{
		Name:            in.Name,
		ProjectID:       idPtr[entity.ProjectKind](in.ProjectID),
		StorageVolumeID: idPtr[entity.StorageVolumeKind](in.StorageVolumeID),
		Cloneable:       in.Cloneable,
	}
	if in.UsageMode != nil {
		u := vfolder.UsageMode(strings.ToLower(string(*in.UsageMode)))
		out.UsageMode = &u
	}
	if in.DefaultMountPermission != nil {
		p, err := mountPermissionOf(*in.DefaultMountPermission, errcode.Create)
		if err != nil {
			return out, err
		}
		out.DefaultMountPermission = &p
	}
	return out, nil
}

func vfolderUpdateInput(in gen.UpdateVFolderInput) (vfolder.UpdateInput, error) {
	out := vfolder.UpdateInput{Name: setOf(in.Name), Cloneable: setOf(in.Cloneable)}
	if in.DefaultMountPermission != nil {
		p, err := mountPermissionOf(*in.DefaultMountPermission, errcode.Update)
		if err != nil {
			return out, err
		}
		out.DefaultMountPermission = patch.Set(p)
	}
	return out, nil
}

func vfolderPurgeOptions(cascade, force *bool) vfolder.PurgeOptions {
	return vfolder.PurgeOptions{CascadeModelCard: cascade != nil && *cascade, Force: force != nil && *force}
}

func vfolderOrders(keys []*gen.VFolderOrderBy) []query.Order[vfolder.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[vfolder.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field vfolder.OrderField
			dir   *gen.OrderDirection
		}{
			{vfolder.OrderName, k.Name}, {vfolder.OrderUsageMode, k.UsageMode}, {vfolder.OrderState, k.State},
			{vfolder.OrderCreatedAt, k.CreatedAt}, {vfolder.OrderUpdatedAt, k.UpdatedAt}, {vfolder.OrderDeletedAt, k.DeletedAt},
		} {
			if e.dir != nil {
				out = append(out, query.Order[vfolder.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// vfolderBaseFilter converts the fields of the entity.
func vfolderBaseFilter(f gen.VFolderFilter) vfolder.Filter {
	out := vfolder.Filter{Cloneable: f.Cloneable}
	out.EntityID, out.ProjectID = uuidFilter(f.EntityID), uuidFilter(f.ProjectID)
	out.CreatorID, out.StorageVolumeID = uuidFilter(f.CreatorID), uuidFilter(f.StorageVolumeID)
	out.Name = stringFilter(f.Name)
	if s := f.UsageMode; s != nil {
		out.UsageMode = enumFilter[gen.VFolderUsageMode, vfolder.UsageMode](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.VFolderState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.VFolderDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.CreatedAt, out.UpdatedAt, out.DeletedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt), timeFilter(f.DeletedAt)
	return out
}

// vfolderAutoMountRelation converts the condition on the auto mounts of a vfolder.
func vfolderAutoMountRelation(r *gen.VFolderAutoMountRelationFilter) (*vfolder.AutoMountRelationFilter, error) {
	if r == nil {
		return nil, nil
	}
	out := &vfolder.AutoMountRelationFilter{Exists: r.Exists}
	for _, e := range []struct {
		in  *gen.VFolderAutoMountFilter
		out **vfolder.AutoMountFilter
	}{{r.Some, &out.Some}, {r.Every, &out.Every}, {r.None, &out.None}} {
		if e.in == nil {
			continue
		}
		f, err := vfolderAutoMountFilter(*e.in)
		if err != nil {
			return nil, err
		}
		*e.out = &f
	}
	return out, nil
}

func vfolderAdminFilter(f gen.AdminVFolderFilter) (vfolder.Filter, error) {
	out := vfolderBaseFilter(gen.VFolderFilter{
		EntityID: f.EntityID, Name: f.Name, ProjectID: f.ProjectID, CreatorID: f.CreatorID, StorageVolumeID: f.StorageVolumeID,
		UsageMode: f.UsageMode, Cloneable: f.Cloneable, State: f.State, DesiredState: f.DesiredState,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, DeletedAt: f.DeletedAt,
	})
	var err error
	out.Labels = entityLabelRelationFilter(f.Labels)
	if out.AutoMounts, err = vfolderAutoMountRelation(f.AutoMounts); err != nil {
		return out, err
	}
	if out.And, err = vfolderNested(f.And, vfolderAdminFilter); err != nil {
		return out, err
	}
	if out.Or, err = vfolderNested(f.Or, vfolderAdminFilter); err != nil {
		return out, err
	}
	out.Not, err = vfolderNested(f.Not, vfolderAdminFilter)
	return out, err
}

func vfolderScopedFilter(f gen.ScopedVFolderFilter) (vfolder.Filter, error) {
	out := vfolderBaseFilter(gen.VFolderFilter{
		EntityID: f.EntityID, Name: f.Name, ProjectID: f.ProjectID, CreatorID: f.CreatorID, StorageVolumeID: f.StorageVolumeID,
		UsageMode: f.UsageMode, Cloneable: f.Cloneable, State: f.State, DesiredState: f.DesiredState,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, DeletedAt: f.DeletedAt,
	})
	var err error
	out.Labels = entityLabelRelationFilter(f.Labels)
	if out.AutoMounts, err = vfolderAutoMountRelation(f.AutoMounts); err != nil {
		return out, err
	}
	if out.And, err = vfolderNested(f.And, vfolderScopedFilter); err != nil {
		return out, err
	}
	if out.Or, err = vfolderNested(f.Or, vfolderScopedFilter); err != nil {
		return out, err
	}
	out.Not, err = vfolderNested(f.Not, vfolderScopedFilter)
	return out, err
}

func vfolderNested[T any](list []*T, conv func(T) (vfolder.Filter, error)) ([]vfolder.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]vfolder.Filter, len(list))
	for i, f := range list {
		c, err := conv(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func vfolderScopeOf(s gen.VFolderScope) vfolder.Scope {
	var out vfolder.Scope
	for _, id := range s.DomainIds {
		out.Domains = append(out.Domains, domainID(id))
	}
	for _, id := range s.ProjectIds {
		out.Projects = append(out.Projects, projectID(id))
	}
	for _, id := range s.UserIds {
		out.Users = append(out.Users, userID(id))
	}
	return out
}

// vfoldersOf lists the vfolders of one project or user: the list field under a parent. A parent
// scope in which the acting user lacks the READ of the vfolder has an empty page, not Forbidden.
// It calls ListUnder once for the field, as the field of a search is not batched.
func (r *Resolver) vfoldersOf(ctx context.Context, scope vfolder.Scope, filter *gen.VFolderFilter, orderBy []*gen.VFolderOrderBy, limit, offset *int) (*gen.VFolderPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := vfolder.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = vfolderBaseFilter(*filter)
	}
	if orderBy != nil {
		in.Order = vfolderOrders(orderBy)
	}
	res, err := r.VFolders.ListUnder(ctx, scope, in)
	if err != nil {
		return nil, err
	}
	return vfolderPage(res), nil
}

// vfolderNodes is the batch function of the VFolder loader: it reads the vfolders of keys in
// one bulk get and answers one node per key, in the order of keys. A vfolder that is missing or
// unreadable, and a key that is not of a row, is a nil node and no error.
func (r *Resolver) vfolderNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.VFolderID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, vfolderID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.VFolders.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.VFolder, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = vfolderNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// vfolderGroups returns the group fields a request sets, in the fixed order of the fields.
func vfolderGroups(g *gen.VFolderGroupBy) ([]query.Group[vfolder.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[vfolder.GroupField]
	for _, e := range []struct {
		field vfolder.GroupField
		group *gen.EnumGroup
	}{{vfolder.GroupState, g.State}, {vfolder.GroupDesiredState, g.DesiredState}, {vfolder.GroupUsageMode, g.UsageMode}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, vfolderapi.InvalidFilter(vfolderapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[vfolder.GroupField]{Field: e.field})
	}
	for _, e := range []struct {
		field vfolder.GroupField
		group *gen.UUIDGroup
	}{{vfolder.GroupProjectID, g.ProjectID}, {vfolder.GroupStorageVolumeID, g.StorageVolumeID}} {
		if e.group != nil {
			out = append(out, query.Group[vfolder.GroupField]{Field: e.field})
		}
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[vfolder.GroupField]{Field: vfolder.GroupCreatedAt, Interval: &interval, Timezone: &tz})
	}
	return out, nil
}

func vfolderAggregateOrders(keys []*gen.VFolderAggregateOrderBy) []query.Order[vfolder.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[vfolder.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part vfolder.AggregatePart
			dir  *gen.OrderDirection
		}{
			{vfolder.PartState, k.State}, {vfolder.PartDesiredState, k.DesiredState}, {vfolder.PartUsageMode, k.UsageMode},
			{vfolder.PartProjectID, k.ProjectID}, {vfolder.PartStorageVolumeID, k.StorageVolumeID},
			{vfolder.PartCreatedAt, k.CreatedAt}, {vfolder.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[vfolder.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func vfolderAggregate(groups []query.Group[vfolder.GroupField], res query.AggregateResult) *gen.VFolderAggregate {
	out := &gen.VFolderAggregate{Total: &gen.VFolderAggregateValues{Count: res.Total.Count}, Groups: make([]*gen.VFolderAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, &gen.VFolderAggregateGroup{Key: vfolderGroupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// vfolderGroupKey puts the keys of a group on the fields of the request; a field not in the
// request is null.
func vfolderGroupKey(groups []query.Group[vfolder.GroupField], keys []query.GroupKey) *gen.VFolderGroupKey {
	out := &gen.VFolderGroupKey{}
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case vfolder.GroupState:
			if k.Text != nil {
				s := gen.VFolderState(strings.ToUpper(*k.Text))
				out.State = &s
			}
		case vfolder.GroupDesiredState:
			if k.Text != nil {
				s := gen.VFolderDesiredState(strings.ToUpper(*k.Text))
				out.DesiredState = &s
			}
		case vfolder.GroupUsageMode:
			if k.Text != nil {
				s := gen.VFolderUsageMode(strings.ToUpper(*k.Text))
				out.UsageMode = &s
			}
		case vfolder.GroupProjectID:
			out.ProjectID = k.UUID
		case vfolder.GroupStorageVolumeID:
			out.StorageVolumeID = k.UUID
		case vfolder.GroupCreatedAt:
			out.CreatedAt = k.Time
		}
	}
	return out
}

// vfolderScopedInput converts the arguments of a scoped search.
func (r *Resolver) vfolderScopedInput(ctx context.Context, filter *gen.ScopedVFolderFilter, orderBy []*gen.VFolderOrderBy, limit, offset *int) (vfolder.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return vfolder.SearchInput{}, err
	}
	in := vfolder.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		if in.Filter, err = vfolderScopedFilter(*filter); err != nil {
			return in, err
		}
	}
	if orderBy != nil {
		in.Order = vfolderOrders(orderBy)
	}
	return in, nil
}

// vfolderAutoMountFilter converts the fields of an auto mount of the filter of a vfolder.
func vfolderAutoMountFilter(f gen.VFolderAutoMountFilter) (vfolder.AutoMountFilter, error) {
	var out vfolder.AutoMountFilter
	out.EntityID, out.ProjectID, out.UserID = uuidFilter(f.EntityID), uuidFilter(f.ProjectID), uuidFilter(f.UserID)
	out.VFolderID = uuidFilter(f.VfolderID)
	out.MountDestination = stringFilter(f.MountDestination)
	if s := f.MountPermission; s != nil {
		perm, err := vfolderPermissionFilter(enumFilter[gen.VFolderMountPermission, vfolder.MountPermission](s.Equals, s.NotEquals, s.In, s.NotIn))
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

// vfolderPermissionFilter changes the names of a filter on the mount permission (read_only and
// read_write after the conversion of the enum) to the ro and rw the rows hold.
func vfolderPermissionFilter(f *query.EnumFilter[vfolder.MountPermission]) (*query.EnumFilter[vfolder.MountPermission], error) {
	var err error
	conv := func(p vfolder.MountPermission) vfolder.MountPermission {
		v, ok := vfolder.MountPermissionOf(string(p))
		if !ok && err == nil {
			err = vfolderapi.InvalidFilter("mountPermission is NONE, READ_ONLY or READ_WRITE")
		}
		return v
	}
	one := func(p *vfolder.MountPermission) *vfolder.MountPermission {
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
