package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/permissionapi"
	"github.com/lablup/backend.ai/internal/api/roleapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
)

// roleResolvers is the part of the Resolver the Role resolvers read: its Ops and its node
// loaders.
type roleResolvers struct {
	// Roles runs the operations of the role. It is set at the start of the manager.
	Roles roleapi.Ops
	// RoleUsers runs the operations of the relation of roles and users.
	RoleUsers roleapi.UserOps
}

// UseRoles sets the Ops of the role and of the relation of roles and users.
func (r *Resolver) UseRoles(ops roleapi.Ops, users roleapi.UserOps) {
	r.Roles, r.RoleUsers = ops, users
}

func (*roleResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[roleTypeName] = dataloadgen.NewLoader(r.roleNodes, opts...)
	nodes[roleUserTypeName] = dataloadgen.NewLoader(r.roleUserNodes, opts...)
}

const (
	// roleTypeName is the GraphQL type name of a role, the type name of its Relay id.
	roleTypeName = "Role"
	// roleUserTypeName is the GraphQL type name of the relation of a role and a user.
	roleUserTypeName = "RoleUser"
)

func roleID(id uuid.UUID) entity.RoleID { return entity.NewID[entity.RoleKind](id) }

func roleIDs(ids []uuid.UUID) []entity.RoleID {
	out := make([]entity.RoleID, len(ids))
	for i, id := range ids {
		out[i] = roleID(id)
	}
	return out
}

func roleNode(v role.Role) *gen.Role {
	out := &gen.Role{
		ID:          compat.EncodeID(roleTypeName, v.ID),
		EntityID:    v.ID.UUID(),
		Name:        v.Name,
		Description: v.Description,
		Source:      gen.RoleSource(strings.ToUpper(string(v.Source))),
		State:       gen.RoleState(strings.ToUpper(string(v.State))),
		AutoAssign:  v.AutoAssign,
		ScopeType:   string(v.ScopeType),
		ScopeID:     v.ScopeID,
		CreatedAt:   v.CreatedAt,
		UpdatedAt:   v.UpdatedAt,
	}
	if v.RolePresetID != nil {
		id := v.RolePresetID.UUID()
		out.RolePresetID = &id
	}
	return out
}

func roleList(in []role.Role) []*gen.Role {
	out := make([]*gen.Role, len(in))
	for i, v := range in {
		out[i] = roleNode(v)
	}
	return out
}

func rolePartial(res query.Partial[entity.RoleID, role.Role]) *gen.PartialBulkRolePayload {
	out := &gen.PartialBulkRolePayload{Successes: roleList(res.Successes), Failed: make([]*gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: roleapi.FailureMessage(f.Err)})
	}
	return out
}

func roleOwnerScope(s *gen.RoleOwnerScope) (role.OwnerScope, error) {
	switch {
	case s == nil:
	case s.DomainID != nil && s.ProjectID == nil && s.UserID == nil:
		return role.OwnerScope{ID: entity.NewID[entity.DomainKind](*s.DomainID).Runtime()}, nil
	case s.ProjectID != nil && s.DomainID == nil && s.UserID == nil:
		return role.OwnerScope{ID: projectID(*s.ProjectID).Runtime()}, nil
	case s.UserID != nil && s.DomainID == nil && s.ProjectID == nil:
		return role.OwnerScope{ID: entity.NewID[entity.UserKind](*s.UserID).Runtime()}, nil
	}
	return role.OwnerScope{}, roleapi.InvalidInput(errcode.Create, "exactly one of domainId, projectId and userId is required")
}

func roleUpdateInput(in gen.UpdateRoleInput) role.UpdateInput {
	out := role.UpdateInput{Name: in.Name, AutoAssign: in.AutoAssign}
	if v, ok := in.Description.ValueOK(); ok {
		if v == nil {
			out.Description = patch.Null[string]()
		} else {
			out.Description = patch.Set(*v)
		}
	}
	return out
}

func roleOrders(keys []*gen.RoleOrderBy) []query.Order[role.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[role.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[role.OrderField]{Field: role.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[role.OrderField]{Field: role.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[role.OrderField]{Field: role.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

// roleFilterFields is the fields the admin and the scoped filter of a role share.
type roleFilterFields struct {
	EntityID     *gen.UUIDFilter
	Name         *gen.StringFilter
	Description  *gen.StringFilter
	Source       *gen.RoleSourceEnumFilter
	State        *gen.RoleStateEnumFilter
	AutoAssign   *bool
	ScopeType    *gen.StringFilter
	ScopeID      *gen.UUIDFilter
	RolePresetID *gen.UUIDFilter
	CreatedAt    *gen.DateTimeFilter
	UpdatedAt    *gen.DateTimeFilter
	Users        *gen.RoleUserRelationFilter
	Permissions  *gen.PermissionRelationFilter
	RolePreset   *gen.RolePresetRelationFilter
}

func roleBaseFilter(f roleFilterFields) role.Filter {
	out := role.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Description: stringFilter(f.Description),
		AutoAssign: f.AutoAssign, ScopeType: stringFilter(f.ScopeType), ScopeID: uuidFilter(f.ScopeID),
		RolePresetID: uuidFilter(f.RolePresetID), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		Users: roleUserRelation(f.Users), Permissions: permissionRelation(f.Permissions), RolePreset: rolePresetRelation(f.RolePreset),
	}
	if f.Source != nil {
		out.Source = enumFilter[gen.RoleSource, role.Source](f.Source.Equals, f.Source.NotEquals, f.Source.In, f.Source.NotIn)
	}
	if f.State != nil {
		out.State = enumFilter[gen.RoleState, lifecycle.State](f.State.Equals, f.State.NotEquals, f.State.In, f.State.NotIn)
	}
	return out
}

func adminRoleFilter(f gen.AdminRoleFilter) (role.Filter, error) {
	out := roleBaseFilter(roleFilterFields{
		f.EntityID, f.Name, f.Description, f.Source, f.State, f.AutoAssign, f.ScopeType, f.ScopeID,
		f.RolePresetID, f.CreatedAt, f.UpdatedAt, f.Users, f.Permissions, f.RolePreset,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	var err error
	if out.And, err = nestedRoleFilters(f.And, adminRoleFilter); err != nil {
		return role.Filter{}, err
	}
	if out.Or, err = nestedRoleFilters(f.Or, adminRoleFilter); err != nil {
		return role.Filter{}, err
	}
	if out.Not, err = nestedRoleFilters(f.Not, adminRoleFilter); err != nil {
		return role.Filter{}, err
	}
	return out, nil
}

func scopedRoleFilter(f gen.ScopedRoleFilter) (role.Filter, error) {
	out := roleBaseFilter(roleFilterFields{
		f.EntityID, f.Name, f.Description, f.Source, f.State, f.AutoAssign, f.ScopeType, f.ScopeID,
		f.RolePresetID, f.CreatedAt, f.UpdatedAt, f.Users, f.Permissions, f.RolePreset,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	var err error
	if out.And, err = nestedRoleFilters(f.And, scopedRoleFilter); err != nil {
		return role.Filter{}, err
	}
	if out.Or, err = nestedRoleFilters(f.Or, scopedRoleFilter); err != nil {
		return role.Filter{}, err
	}
	if out.Not, err = nestedRoleFilters(f.Not, scopedRoleFilter); err != nil {
		return role.Filter{}, err
	}
	return out, nil
}

func nestedRoleFilters[F any](list []*F, conv func(F) (role.Filter, error)) ([]role.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]role.Filter, len(list))
	for i, f := range list {
		c, err := conv(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func rolePresetFilter(f *gen.RolePresetFilter) *role.PresetFilter {
	if f == nil {
		return nil
	}
	out := role.PresetFilter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), ScopeType: stringFilter(f.ScopeType), ScopeID: uuidFilter(f.ScopeID),
		AutoAssign: f.AutoAssign, AutoAssignToOwner: f.AutoAssignToOwner, CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if f.State != nil {
		out.State = enumFilter[gen.RolePresetState, lifecycle.State](f.State.Equals, f.State.NotEquals, f.State.In, f.State.NotIn)
	}
	return &out
}

func rolePresetRelation(f *gen.RolePresetRelationFilter) *role.PresetRelation {
	if f == nil {
		return nil
	}
	return &role.PresetRelation{Some: rolePresetFilter(f.Some), Every: rolePresetFilter(f.Every), None: rolePresetFilter(f.None), Exists: f.Exists}
}

func roleUserFilter(f *gen.RoleUserFilter) role.UserFilter {
	if f == nil {
		return role.UserFilter{}
	}
	return role.UserFilter{RoleID: uuidFilter(f.RoleID), UserID: uuidFilter(f.UserID), GrantedBy: uuidFilter(f.GrantedBy), GrantedAt: timeFilter(f.GrantedAt)}
}

func roleUserRelation(f *gen.RoleUserRelationFilter) *role.UserRelationFilter {
	if f == nil {
		return nil
	}
	conv := func(in *gen.RoleUserFilter) *role.UserFilter {
		if in == nil {
			return nil
		}
		c := roleUserFilter(in)
		return &c
	}
	return &role.UserRelationFilter{Some: conv(f.Some), Every: conv(f.Every), None: conv(f.None), Exists: f.Exists}
}

func roleGroups(g *gen.RoleGroupBy) ([]query.Group[role.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[role.GroupField]
	add := func(f role.GroupField) { out = append(out, query.Group[role.GroupField]{Field: f}) }
	if g.ScopeType != nil {
		add(role.GroupScopeType)
	}
	for _, e := range []struct {
		field role.GroupField
		group *gen.EnumGroup
	}{{role.GroupSource, g.Source}, {role.GroupState, g.State}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, roleapi.InvalidFilter("includeEmpty of a group is not supported")
		}
		add(e.field)
	}
	if g.RolePresetID != nil {
		add(role.GroupRolePreset)
	}
	if g.CreatedAt != nil {
		interval, tz := aggregateInterval(g.CreatedAt.Interval), g.CreatedAt.Timezone
		out = append(out, query.Group[role.GroupField]{Field: role.GroupCreatedAt, Interval: &interval, Timezone: &tz})
	}
	return out, nil
}

func roleAggregateOrders(keys []*gen.RoleAggregateOrderBy) []query.Order[role.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[role.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part role.AggregatePart
			dir  *gen.OrderDirection
		}{
			{role.PartScopeType, k.ScopeType}, {role.PartSource, k.Source}, {role.PartState, k.State},
			{role.PartRolePreset, k.RolePresetID}, {role.PartCreatedAt, k.CreatedAt}, {role.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[role.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func roleAggregate(groups []query.Group[role.GroupField], res query.AggregateResult) *gen.RoleAggregate {
	out := &gen.RoleAggregate{Total: &gen.RoleAggregateValues{Count: res.Total.Count}, Groups: make([]*gen.RoleAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		key := &gen.RoleGroupKey{}
		for i, f := range groups {
			k := g.Keys[i]
			switch f.Field {
			case role.GroupScopeType:
				key.ScopeType = k.Text
			case role.GroupSource:
				if k.Text != nil {
					s := gen.RoleSource(strings.ToUpper(*k.Text))
					key.Source = &s
				}
			case role.GroupState:
				if k.Text != nil {
					s := gen.RoleState(strings.ToUpper(*k.Text))
					key.State = &s
				}
			case role.GroupRolePreset:
				key.RolePresetID = k.UUID
			case role.GroupCreatedAt:
				key.CreatedAt = k.Time
			}
		}
		out.Groups = append(out.Groups, &gen.RoleAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func roleConnection(p role.CursorPage, skip query.Skip) *gen.RoleConnection {
	out := &gen.RoleConnection{Edges: make([]*gen.RoleEdge, 0, len(p.Items)), PageInfo: &gen.PageInfo{HasNextPage: p.HasNext}}
	for _, it := range p.Items {
		edge := &gen.RoleEdge{Cursor: it.Cursor}
		if !skip.Items {
			edge.Node = roleNode(it.Role)
		}
		out.Edges = append(out.Edges, edge)
	}
	if n := len(p.Items); n > 0 {
		out.PageInfo.StartCursor = &p.Items[0].Cursor
		out.PageInfo.EndCursor = &p.Items[n-1].Cursor
	}
	return out
}

// roleScopes turns a scope argument into the scopes of a search.
func roleScopes(s gen.RoleScope) []role.Scope {
	var out []role.Scope
	for _, id := range s.DomainIds {
		out = append(out, role.Scope{ID: entity.NewID[entity.DomainKind](id).Runtime()})
	}
	for _, id := range s.ProjectIds {
		out = append(out, role.Scope{ID: projectID(id).Runtime()})
	}
	for _, id := range s.UserIds {
		out = append(out, role.Scope{ID: entity.NewID[entity.UserKind](id).Runtime()})
	}
	return out
}

func roleUserNode(v role.RoleUser) *gen.RoleUser {
	out := &gen.RoleUser{
		ID:        compat.EncodePairID(roleUserTypeName, v.RoleID.UUID(), v.UserID.UUID()),
		RoleID:    v.RoleID.UUID(),
		UserID:    v.UserID.UUID(),
		GrantedAt: v.GrantedAt,
	}
	if v.GrantedBy != nil {
		id := v.GrantedBy.UUID()
		out.GrantedBy = &id
	}
	return out
}

func roleUserPairs(items []*gen.RoleUserPairInput) []role.UserPair {
	out := make([]role.UserPair, len(items))
	for i, it := range items {
		out[i] = role.UserPair{RoleID: roleID(it.RoleID), UserID: entity.NewID[entity.UserKind](it.UserID)}
	}
	return out
}

func roleUserFailures(failed []query.Failure[role.UserPair]) []*gen.RoleUserFailure {
	out := make([]*gen.RoleUserFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, &gen.RoleUserFailure{RoleID: f.ID.RoleID.UUID(), UserID: f.ID.UserID.UUID(), Message: roleapi.FailureMessage(f.Err)})
	}
	return out
}

func unlinkedRoleUser(p role.UserPair) *gen.UnlinkedRoleUser {
	return &gen.UnlinkedRoleUser{
		PurgedID: compat.EncodePairID(roleUserTypeName, p.RoleID.UUID(), p.UserID.UUID()),
		RoleID:   p.RoleID.UUID(), UserID: p.UserID.UUID(),
	}
}

func roleUserOrders(keys []*gen.RoleUserOrderBy) []query.Order[role.UserOrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[role.UserOrderField], 0, len(keys))
	for _, k := range keys {
		if k.GrantedAt != nil {
			out = append(out, query.Order[role.UserOrderField]{Field: role.OrderGrantedAt, Direction: orderDirection(*k.GrantedAt)})
		}
	}
	return out
}

func roleUserPage(res query.Result[role.RoleUser]) *gen.RoleUserPage {
	out := &gen.RoleUserPage{Items: make([]*gen.RoleUser, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, roleUserNode(v))
	}
	return out
}

func scopedRoleUserFilter(f *gen.ScopedRoleUserFilter) role.UserFilter {
	if f == nil {
		return role.UserFilter{}
	}
	out := role.UserFilter{RoleID: uuidFilter(f.RoleID), UserID: uuidFilter(f.UserID), GrantedBy: uuidFilter(f.GrantedBy), GrantedAt: timeFilter(f.GrantedAt)}
	for _, n := range f.And {
		out.And = append(out.And, scopedRoleUserFilter(n))
	}
	for _, n := range f.Or {
		out.Or = append(out.Or, scopedRoleUserFilter(n))
	}
	for _, n := range f.Not {
		out.Not = append(out.Not, scopedRoleUserFilter(n))
	}
	return out
}

func adminRoleUserFilter(f *gen.AdminRoleUserFilter) role.UserFilter {
	if f == nil {
		return role.UserFilter{}
	}
	out := role.UserFilter{RoleID: uuidFilter(f.RoleID), UserID: uuidFilter(f.UserID), GrantedBy: uuidFilter(f.GrantedBy), GrantedAt: timeFilter(f.GrantedAt)}
	for _, n := range f.And {
		out.And = append(out.And, adminRoleUserFilter(n))
	}
	for _, n := range f.Or {
		out.Or = append(out.Or, adminRoleUserFilter(n))
	}
	for _, n := range f.Not {
		out.Not = append(out.Not, adminRoleUserFilter(n))
	}
	return out
}

// roleNodes is the batch function of the Role loader: one bulk get of the roles of keys. A role
// that is missing or unreadable is a nil node.
func (r *Resolver) roleNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.RoleID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, roleID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Roles.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Role, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = roleNode(v)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// roleUserNodes is the batch function of the RoleUser loader, keyed by the pair of the role and
// the user.
func (r *Resolver) roleUserNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []role.UserPair
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, role.UserPair{RoleID: roleID(k.First), UserID: entity.NewID[entity.UserKind](k.Second)})
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.RoleUsers.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[role.UserPair]*gen.RoleUser, len(res.Successes))
	for _, v := range res.Successes {
		found[v.UserPair] = roleUserNode(v)
	}
	for i, k := range keys {
		if k.isRow() {
			continue
		}
		if n, ok := found[role.UserPair{RoleID: roleID(k.First), UserID: entity.NewID[entity.UserKind](k.Second)}]; ok {
			out[i] = n
		}
	}
	return out, nil
}

// permissionBit converts a GraphQL permission bit to the bit of the permission decision.
func permissionBit(b gen.PermissionBit) int {
	switch b {
	case gen.PermissionBitRead:
		return int(rbac.PermissionRead)
	case gen.PermissionBitUpdate:
		return int(rbac.PermissionUpdate)
	case gen.PermissionBitCreate:
		return int(rbac.PermissionCreate)
	case gen.PermissionBitSoftDelete:
		return int(rbac.PermissionSoftDelete)
	case gen.PermissionBitHardDelete:
		return int(rbac.PermissionHardDelete)
	}
	return 0
}

// permissionBitName converts a stored bit to the GraphQL value; one that is no operation is an error.
func permissionBitName(bit int) (gen.PermissionBit, error) {
	name, err := permissionapi.BitName(rbac.Permission(bit))
	if err != nil {
		return "", err
	}
	return gen.PermissionBit(strings.ToUpper(name)), nil
}

// permissionBitNames is permissionBitName for a list.
func permissionBitNames(bits []rbac.Permission) ([]gen.PermissionBit, error) {
	out := make([]gen.PermissionBit, len(bits))
	for i, b := range bits {
		name, err := permissionBitName(int(b))
		if err != nil {
			return nil, err
		}
		out[i] = name
	}
	return out, nil
}

func permissionBitFilter(f *gen.PermissionBitEnumFilter) *query.EnumFilter[int] {
	if f == nil {
		return nil
	}
	conv := func(v *gen.PermissionBit) *int {
		if v == nil {
			return nil
		}
		b := permissionBit(*v)
		return &b
	}
	list := func(vs []gen.PermissionBit) []int {
		if vs == nil {
			return nil
		}
		out := make([]int, len(vs))
		for i, v := range vs {
			out[i] = permissionBit(v)
		}
		return out
	}
	return &query.EnumFilter[int]{Equals: conv(f.Equals), NotEquals: conv(f.NotEquals), In: list(f.In), NotIn: list(f.NotIn)}
}

func rolePermissionFilter(f *gen.PermissionFilter) *role.PermissionFilter {
	if f == nil {
		return nil
	}
	return &role.PermissionFilter{
		FieldID: uuidFilter(f.FieldID), RoleID: uuidFilter(f.RoleID), EntityType: stringFilter(f.EntityType),
		Permission: permissionBitFilter(f.Permission), AllFields: f.AllFields, CreatedAt: timeFilter(f.CreatedAt),
	}
}

func permissionRelation(f *gen.PermissionRelationFilter) *role.PermissionRelation {
	if f == nil {
		return nil
	}
	return &role.PermissionRelation{
		Some: rolePermissionFilter(f.Some), Every: rolePermissionFilter(f.Every), None: rolePermissionFilter(f.None), Exists: f.Exists,
	}
}
