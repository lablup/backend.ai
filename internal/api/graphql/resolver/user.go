package resolver

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// userResolvers is the part of the Resolver the User resolvers read: its Ops and its node
// loader.
type userResolvers struct {
	// Users runs the operations of the user. It is set at the start of the manager.
	Users userapi.Ops
}

// UseUsers sets the Ops of the user.
func (r *Resolver) UseUsers(ops userapi.Ops) { r.Users = ops }

func (*userResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[userTypeName] = dataloadgen.NewLoader(r.userNodes, opts...)
}

// userTypeName is the GraphQL type name of a user, the type name of its Relay id.
const userTypeName = "User"

func userID(id uuid.UUID) entity.UserID { return entity.NewID[entity.UserKind](id) }

func userIDs(ids []uuid.UUID) []entity.UserID {
	out := make([]entity.UserID, len(ids))
	for i, id := range ids {
		out[i] = userID(id)
	}
	return out
}

func idPtr[K entity.Kind](p *uuid.UUID) *entity.ID[K] {
	if p == nil {
		return nil
	}
	id := entity.NewID[K](*p)
	return &id
}

func uuidPtr[K entity.Kind](id *entity.ID[K]) *uuid.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}

func checkedInt32(op errcode.Operation, name string, p *int) (*int32, error) {
	if p == nil {
		return nil, nil
	}
	n, err := user.Int32(op, name, *p)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func intPtr(p *int32) *int {
	if p == nil {
		return nil
	}
	n := int(*p)
	return &n
}

func userNode(u user.User) *gen.User {
	out := &gen.User{
		ID:                       compat.EncodeID(userTypeName, u.ID),
		EntityID:                 u.ID.UUID(),
		Username:                 u.Username,
		Email:                    u.Email,
		FullName:                 u.FullName,
		Description:              u.Description,
		IntegrationName:          u.IntegrationName,
		Role:                     gen.UserRole(strings.ToUpper(string(u.Role))),
		DomainID:                 u.DomainID.UUID(),
		ResourcePolicyID:         u.ResourcePolicyID.UUID(),
		StoragePolicyID:          u.StoragePolicyID.UUID(),
		StorageProfileID:         uuidPtr(u.StorageProfileID),
		SessionProfileID:         uuidPtr(u.SessionProfileID),
		IsActive:                 u.IsActive,
		EmailVerified:            u.EmailVerified,
		Totp:                     &gen.UserTotp{Activated: u.TOTP.Activated, ActivatedAt: u.TOTP.ActivatedAt},
		Container:                &gen.UserContainer{UID: intPtr(u.ContainerUID), MainGid: intPtr(u.ContainerMainGID)},
		State:                    gen.UserState(strings.ToUpper(string(u.State))),
		CreatedAt:                u.CreatedAt,
		UpdatedAt:                u.UpdatedAt,
		ResourceGroupAssignments: []*gen.UserResourceGroupAssignment{},
		StorageGroupAssignments:  []*gen.UserStorageGroupAssignment{},
	}
	if u.Password != nil {
		out.Password = &gen.UserPassword{ChangeRequired: u.Password.ChangeRequired, ChangedAt: u.Password.ChangedAt}
	}
	for _, p := range u.AllowedClientIPs {
		out.AllowedClientIps = append(out.AllowedClientIps, p.String())
	}
	if u.DesiredState != lifecycle.NoRequest {
		s := gen.UserDesiredState(strings.ToUpper(string(u.DesiredState)))
		out.DesiredState = &s
	}
	return out
}

func userPayload(res query.Partial[entity.UserID, user.User]) *gen.PartialBulkUserPayload {
	out := &gen.PartialBulkUserPayload{
		Successes: make([]*gen.User, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, u := range res.Successes {
		out.Successes = append(out.Successes, userNode(u))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: userapi.FailureMessage(f.Err)})
	}
	return out
}

func prefixList(ss []string, op errcode.Operation) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, aerr := netip.ParseAddr(s)
			if aerr != nil {
				return nil, userapi.InvalidInput(op, fmt.Sprintf("%q is not an address or a prefix", s))
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		out[i] = p
	}
	return out, nil
}

func userCreateInput(in gen.CreateUserInput) (user.CreateInput, error) {
	out := user.CreateInput{
		DomainID:         entity.NewID[entity.DomainKind](in.DomainID),
		Email:            in.Email,
		Username:         in.Username,
		Password:         in.Password,
		Role:             user.RoleUser,
		IsActive:         true,
		FullName:         in.FullName,
		Description:      in.Description,
		IntegrationName:  in.IntegrationName,
		ResourcePolicyID: idPtr[entity.ResourcePolicyKind](in.ResourcePolicyID),
		StoragePolicyID:  idPtr[entity.StoragePolicyKind](in.StoragePolicyID),
		StorageProfileID: idPtr[entity.StorageProfileKind](in.StorageProfileID),
		SessionProfileID: idPtr[entity.SessionProfileKind](in.SessionProfileID),
	}
	var err error
	if out.ContainerUID, err = checkedInt32(errcode.Create, "containerUid", in.ContainerUID); err != nil {
		return user.CreateInput{}, err
	}
	if out.ContainerMainGID, err = checkedInt32(errcode.Create, "containerMainGid", in.ContainerMainGid); err != nil {
		return user.CreateInput{}, err
	}
	if in.Role != nil {
		out.Role = user.Role(strings.ToLower(string(*in.Role)))
	}
	if in.IsActive != nil {
		out.IsActive = *in.IsActive
	}
	if in.EmailVerified != nil {
		out.EmailVerified = *in.EmailVerified
	}
	if in.NeedPasswordChange != nil {
		out.NeedPasswordChg = *in.NeedPasswordChange
	}
	if in.AllowedClientIps != nil {
		ips, err := prefixList(in.AllowedClientIps, errcode.Create)
		if err != nil {
			return user.CreateInput{}, err
		}
		out.AllowedClientIPs = ips
	}
	for _, id := range in.ProjectIds {
		out.ProjectIDs = append(out.ProjectIDs, entity.NewID[entity.ProjectKind](id))
	}
	return out, nil
}

func setOf[T any](p *T) patch.Value[T] {
	if p == nil {
		return patch.Value[T]{}
	}
	return patch.Set(*p)
}

func idPatch[K entity.Kind](p *uuid.UUID) patch.Value[entity.ID[K]] {
	if p == nil {
		return patch.Value[entity.ID[K]]{}
	}
	return patch.Set(entity.NewID[K](*p))
}

func userUpdateInput(in gen.UpdateUserInput) (user.UpdateInput, error) {
	out := user.UpdateInput{
		Email:            setOf(in.Email),
		Username:         setOf(in.Username),
		Password:         setOf(in.Password),
		IsActive:         setOf(in.IsActive),
		EmailVerified:    setOf(in.EmailVerified),
		NeedPasswordChg:  setOf(in.NeedPasswordChange),
		DomainID:         idPatch[entity.DomainKind](in.DomainID),
		ResourcePolicyID: idPatch[entity.ResourcePolicyKind](in.ResourcePolicyID),
		StoragePolicyID:  idPatch[entity.StoragePolicyKind](in.StoragePolicyID),
	}
	if in.Role != nil {
		out.Role = patch.Set(user.Role(strings.ToLower(string(*in.Role))))
	}
	out.FullName = optionalString(in.FullName.ValueOK())
	out.Description = optionalString(in.Description.ValueOK())
	out.IntegrationName = optionalString(in.IntegrationName.ValueOK())
	out.StorageProfileID = optionalID[entity.StorageProfileKind](in.StorageProfileID.ValueOK())
	out.SessionProfileID = optionalID[entity.SessionProfileKind](in.SessionProfileID.ValueOK())
	var err error
	uid, uidSet := in.ContainerUID.ValueOK()
	if out.ContainerUID, err = optionalInt("containerUid", uid, uidSet); err != nil {
		return user.UpdateInput{}, err
	}
	gid, gidSet := in.ContainerMainGid.ValueOK()
	if out.ContainerMainGID, err = optionalInt("containerMainGid", gid, gidSet); err != nil {
		return user.UpdateInput{}, err
	}
	if ips, ok := in.AllowedClientIps.ValueOK(); ok {
		if ips == nil {
			out.AllowedClientIPs = patch.Null[[]netip.Prefix]()
		} else {
			v, err := prefixList(ips, errcode.Update)
			if err != nil {
				return user.UpdateInput{}, err
			}
			out.AllowedClientIPs = patch.Set(v)
		}
	}
	return out, nil
}

func optionalString(v *string, ok bool) patch.Value[string] {
	switch {
	case !ok:
		return patch.Value[string]{}
	case v == nil:
		return patch.Null[string]()
	}
	return patch.Set(*v)
}

func optionalInt(name string, v *int, ok bool) (patch.Value[int32], error) {
	switch {
	case !ok:
		return patch.Value[int32]{}, nil
	case v == nil:
		return patch.Null[int32](), nil
	}
	n, err := user.Int32(errcode.Update, name, *v)
	if err != nil {
		return patch.Value[int32]{}, err
	}
	return patch.Set(n), nil
}

func optionalID[K entity.Kind](v *uuid.UUID, ok bool) patch.Value[entity.ID[K]] {
	switch {
	case !ok:
		return patch.Value[entity.ID[K]]{}
	case v == nil:
		return patch.Null[entity.ID[K]]()
	}
	return patch.Set(entity.NewID[K](*v))
}

func userOrders(keys []*gen.UserOrderBy) []query.Order[user.OrderField] {
	out := make([]query.Order[user.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[user.OrderField]{Field: user.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[user.OrderField]{Field: user.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.Username != nil:
			out = append(out, query.Order[user.OrderField]{Field: user.OrderUsername, Direction: orderDirection(*k.Username)})
		case k.Email != nil:
			out = append(out, query.Order[user.OrderField]{Field: user.OrderEmail, Direction: orderDirection(*k.Email)})
		}
	}
	return out
}

// globalUserFilter converts the filter of the admin search. The filters on the relations of a
// user, on the container account and on the TOTP state have no counterpart in user.Filter,
// so a request that sets one is rejected rather than ignored.
func globalUserFilter(f gen.AdminUserFilter) (user.Filter, error) {
	if f.Domain != nil || f.Projects != nil || f.Roles != nil || f.Labels != nil || f.ContainerUID != nil ||
		f.ContainerMainGid != nil || f.TotpActivated != nil || f.TotpActivatedAt != nil || f.NeedPasswordChange != nil {
		return user.Filter{}, userapi.InvalidFilter("the filters on domain, projects, roles, labels, the container account, the TOTP state and needPasswordChange are not supported")
	}
	var out user.Filter
	var err error
	out.Username, out.Email, out.FullName = stringFilter(f.Username), stringFilter(f.Email), stringFilter(f.FullName)
	out.Description, out.IntegrationName = stringFilter(f.Description), stringFilter(f.IntegrationName)
	out.EntityID, out.DomainID = uuidFilter(f.EntityID), uuidFilter(f.DomainID)
	out.ResourcePolicyID, out.StoragePolicyID = uuidFilter(f.ResourcePolicyID), uuidFilter(f.StoragePolicyID)
	out.StorageProfileID, out.SessionProfileID = uuidFilter(f.StorageProfileID), uuidFilter(f.SessionProfileID)
	out.IsActive, out.EmailVerified = f.IsActive, f.EmailVerified
	if s := f.Role; s != nil {
		out.Role = enumFilter[gen.UserRole, user.Role](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.UserState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.UserDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	if out.And, err = nestedUserFilters(f.And); err != nil {
		return user.Filter{}, err
	}
	if out.Or, err = nestedUserFilters(f.Or); err != nil {
		return user.Filter{}, err
	}
	if out.Not, err = nestedUserFilters(f.Not); err != nil {
		return user.Filter{}, err
	}
	return out, nil
}

func nestedUserFilters(list []*gen.AdminUserFilter) ([]user.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]user.Filter, len(list))
	for i, f := range list {
		c, err := globalUserFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// userNodes is the batch function of the User loader: it reads the users of keys in one bulk
// get and answers one node per key, in the order of keys. A user that is missing or
// unreadable, and a key that is not of a row, is a nil node and no error.
func (r *Resolver) userNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.UserID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, userID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Users.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.User, len(res.Successes))
	for _, u := range res.Successes {
		found[u.ID.UUID()] = userNode(u)
	}
	for i, k := range keys {
		if u, ok := found[k.First]; ok && k.isRow() {
			out[i] = u
		}
	}
	return out, nil
}
