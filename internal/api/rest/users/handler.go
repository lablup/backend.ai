package usersrest

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/users/gen"
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// Handler implements the generated strict server interface of the tag. An operation whose
// store does not exist yet answers not-implemented.
type Handler struct {
	ops userapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops userapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// CreateUser creates a user.
func (h *Handler) CreateUser(ctx context.Context, req gen.CreateUserRequestObject) (gen.CreateUserResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	u, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateUser201JSONResponse(response(u)), nil
}

// GetUser reads one user.
func (h *Handler) GetUser(ctx context.Context, req gen.GetUserRequestObject) (gen.GetUserResponseObject, error) {
	u, err := h.ops.Get(ctx, userID(req.UserId))
	if err != nil {
		return nil, err
	}
	return gen.GetUser200JSONResponse(response(u)), nil
}

// AdminSearchUsers reads one page of users.
func (h *Handler) AdminSearchUsers(ctx context.Context, req gen.AdminSearchUsersRequestObject) (gen.AdminSearchUsersResponseObject, error) {
	var in user.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.UserPage{Items: make([]gen.User, 0, len(res.Items)), TotalCount: res.Total}
	for _, u := range res.Items {
		out.Items = append(out.Items, response(u))
	}
	return gen.AdminSearchUsers200JSONResponse(out), nil
}

// UpdateUser changes the fields sent.
func (h *Handler) UpdateUser(ctx context.Context, req gen.UpdateUserRequestObject) (gen.UpdateUserResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	u, err := h.ops.Update(ctx, userID(req.UserId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateUser200JSONResponse(response(u)), nil
}

// DeleteUser soft deletes a user.
func (h *Handler) DeleteUser(ctx context.Context, req gen.DeleteUserRequestObject) (gen.DeleteUserResponseObject, error) {
	u, err := h.ops.SoftDelete(ctx, userID(req.UserId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteUser200JSONResponse(response(u)), nil
}

// RestoreUser restores a soft deleted user.
func (h *Handler) RestoreUser(ctx context.Context, req gen.RestoreUserRequestObject) (gen.RestoreUserResponseObject, error) {
	u, err := h.ops.Restore(ctx, userID(req.UserId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreUser200JSONResponse(response(u)), nil
}

// PurgeUser requests the permanent deletion of a soft deleted user.
func (h *Handler) PurgeUser(ctx context.Context, req gen.PurgeUserRequestObject) (gen.PurgeUserResponseObject, error) {
	u, err := h.ops.Purge(ctx, userID(req.UserId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeUser202JSONResponse(response(u)), nil
}

// PartialBulkUpdateUser updates each user of the items.
func (h *Handler) PartialBulkUpdateUser(ctx context.Context, req gen.PartialBulkUpdateUserRequestObject) (gen.PartialBulkUpdateUserResponseObject, error) {
	items := make([]user.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = user.UpdateItem{ID: userID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateUser200JSONResponse(payload(res)), nil
}

// PartialBulkDeleteUser soft deletes each user of the ids.
func (h *Handler) PartialBulkDeleteUser(ctx context.Context, req gen.PartialBulkDeleteUserRequestObject) (gen.PartialBulkDeleteUserResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, userIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteUser200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreUser restores each user of the ids.
func (h *Handler) PartialBulkRestoreUser(ctx context.Context, req gen.PartialBulkRestoreUserRequestObject) (gen.PartialBulkRestoreUserResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, userIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreUser200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeUser requests the permanent deletion of each user of the ids.
func (h *Handler) PartialBulkPurgeUser(ctx context.Context, req gen.PartialBulkPurgeUserRequestObject) (gen.PartialBulkPurgeUserResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, userIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeUser202JSONResponse(payload(res)), nil
}

func userID(id openapi_types.UUID) entity.UserID { return entity.NewID[entity.UserKind](id) }

func userIDs(ids []openapi_types.UUID) []entity.UserID {
	out := make([]entity.UserID, len(ids))
	for i, id := range ids {
		out[i] = userID(id)
	}
	return out
}

// GetMyUser reads the user the request runs as.
func (h *Handler) GetMyUser(ctx context.Context, _ gen.GetMyUserRequestObject) (gen.GetMyUserResponseObject, error) {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return nil, errcode.NewEntity(user.Type(), errcode.Read, errcode.Unauthorized)
	}
	u, err := h.ops.Get(ctx, acting.ID)
	if err != nil {
		return nil, err
	}
	return gen.GetMyUser200JSONResponse(response(u)), nil
}

func notImplemented(op errcode.Operation) error {
	return errcode.NewEntity(user.Type(), op, errcode.NotImplemented)
}

// AdminAggregateUsers is not implemented: the user store has no aggregate yet.
func (h *Handler) AdminAggregateUsers(context.Context, gen.AdminAggregateUsersRequestObject) (gen.AdminAggregateUsersResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// UpdateMyUser is not implemented: the user store has no update of the acting user yet.
func (h *Handler) UpdateMyUser(context.Context, gen.UpdateMyUserRequestObject) (gen.UpdateMyUserResponseObject, error) {
	return nil, notImplemented(errcode.Update)
}

// GetMyClientIp is not implemented.
func (h *Handler) GetMyClientIp(context.Context, gen.GetMyClientIpRequestObject) (gen.GetMyClientIpResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// PartialBulkCreateUser is not implemented: the user store has no partial bulk create yet.
func (h *Handler) PartialBulkCreateUser(context.Context, gen.PartialBulkCreateUserRequestObject) (gen.PartialBulkCreateUserResponseObject, error) {
	return nil, notImplemented(errcode.Create)
}

// ScopedSearchUsers is not implemented: the user search has no project or role scope yet.
func (h *Handler) ScopedSearchUsers(context.Context, gen.ScopedSearchUsersRequestObject) (gen.ScopedSearchUsersResponseObject, error) {
	return nil, notImplemented(errcode.Search)
}

// AdminSearchUsersCursor is not implemented: the user store has no cursor search yet.
func (h *Handler) AdminSearchUsersCursor(context.Context, gen.AdminSearchUsersCursorRequestObject) (gen.AdminSearchUsersCursorResponseObject, error) {
	return nil, notImplemented(errcode.Search)
}

func createInput(b gen.CreateUserInput) (user.CreateInput, error) {
	in := user.CreateInput{
		DomainID:         entity.NewID[entity.DomainKind](b.DomainId),
		Email:            b.Email,
		Username:         b.Username,
		Password:         b.Password,
		Role:             user.RoleUser,
		IsActive:         true,
		FullName:         b.FullName,
		Description:      b.Description,
		IntegrationName:  b.IntegrationName,
		ResourcePolicyID: idOf[entity.ResourcePolicyKind](b.ResourcePolicyId),
		StoragePolicyID:  idOf[entity.StoragePolicyKind](b.StoragePolicyId),
		StorageProfileID: idOf[entity.StorageProfileKind](b.StorageProfileId),
		SessionProfileID: idOf[entity.SessionProfileKind](b.SessionProfileId),
	}
	var err error
	if in.ContainerUID, err = int32Of(errcode.Create, "containerUid", b.ContainerUid); err != nil {
		return user.CreateInput{}, err
	}
	if in.ContainerMainGID, err = int32Of(errcode.Create, "containerMainGid", b.ContainerMainGid); err != nil {
		return user.CreateInput{}, err
	}
	if b.Role != nil {
		in.Role = user.Role(*b.Role)
	}
	if b.IsActive != nil {
		in.IsActive = *b.IsActive
	}
	if b.EmailVerified != nil {
		in.EmailVerified = *b.EmailVerified
	}
	if b.NeedPasswordChange != nil {
		in.NeedPasswordChg = *b.NeedPasswordChange
	}
	if b.AllowedClientIps != nil {
		ips, err := prefixes(*b.AllowedClientIps, errcode.Create)
		if err != nil {
			return user.CreateInput{}, err
		}
		in.AllowedClientIPs = ips
	}
	if b.ProjectIds != nil {
		in.ProjectIDs = make([]entity.ProjectID, len(*b.ProjectIds))
		for i, id := range *b.ProjectIds {
			in.ProjectIDs[i] = entity.NewID[entity.ProjectKind](id)
		}
	}
	return in, nil
}

// updateInput converts an update body. A field left out is omitted and one sent as null is
// cleared where the field allows it.
func updateInput(b gen.UpdateUserInput) (user.UpdateInput, error) {
	in := user.UpdateInput{
		Email:            setPtr(b.Email),
		Username:         setPtr(b.Username),
		Password:         setPtr(b.Password),
		IsActive:         setPtr(b.IsActive),
		EmailVerified:    setPtr(b.EmailVerified),
		NeedPasswordChg:  setPtr(b.NeedPasswordChange),
		FullName:         b.FullName,
		Description:      b.Description,
		IntegrationName:  b.IntegrationName,
		DomainID:         setID[entity.DomainKind](b.DomainId),
		ResourcePolicyID: setID[entity.ResourcePolicyKind](b.ResourcePolicyId),
		StoragePolicyID:  setID[entity.StoragePolicyKind](b.StoragePolicyId),
	}
	if b.Role != nil {
		in.Role = patch.Set(user.Role(*b.Role))
	}
	var err error
	if in.ContainerUID, err = setInt32("containerUid", b.ContainerUid); err != nil {
		return user.UpdateInput{}, err
	}
	if in.ContainerMainGID, err = setInt32("containerMainGid", b.ContainerMainGid); err != nil {
		return user.UpdateInput{}, err
	}
	if in.StorageProfileID, err = nullableID[entity.StorageProfileKind](b.StorageProfileId); err != nil {
		return user.UpdateInput{}, err
	}
	if in.SessionProfileID, err = nullableID[entity.SessionProfileKind](b.SessionProfileId); err != nil {
		return user.UpdateInput{}, err
	}
	switch {
	case b.AllowedClientIps.IsNull():
		in.AllowedClientIPs = patch.Null[[]netip.Prefix]()
	case !b.AllowedClientIps.IsOmitted():
		v, _ := b.AllowedClientIps.Get()
		ips, err := prefixes(v, errcode.Update)
		if err != nil {
			return user.UpdateInput{}, err
		}
		in.AllowedClientIPs = patch.Set(ips)
	}
	return in, nil
}

// nullableID converts a profile id sent as a string: left out is omitted, null clears it.
func nullableID[K entity.Kind](v patch.Value[string]) (patch.Value[entity.ID[K]], error) {
	switch {
	case v.IsOmitted():
		return patch.Value[entity.ID[K]]{}, nil
	case v.IsNull():
		return patch.Null[entity.ID[K]](), nil
	}
	s, _ := v.Get()
	id, err := uuid.Parse(s)
	if err != nil {
		return patch.Value[entity.ID[K]]{}, userapi.InvalidInput(errcode.Update, fmt.Sprintf("%q is not a UUID", s))
	}
	return patch.Set(entity.NewID[K](id)), nil
}

func prefixes(ss []string, op errcode.Operation) ([]netip.Prefix, error) {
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

func setPtr[T any](p *T) patch.Value[T] {
	if p == nil {
		return patch.Value[T]{}
	}
	return patch.Set(*p)
}

func setID[K entity.Kind](p *openapi_types.UUID) patch.Value[entity.ID[K]] {
	if p == nil {
		return patch.Value[entity.ID[K]]{}
	}
	return patch.Set(entity.NewID[K](*p))
}

func setInt32(name string, v patch.Value[int]) (patch.Value[int32], error) {
	switch {
	case v.IsOmitted():
		return patch.Value[int32]{}, nil
	case v.IsNull():
		return patch.Null[int32](), nil
	}
	n, _ := v.Get()
	out, err := user.Int32(errcode.Update, name, n)
	if err != nil {
		return patch.Value[int32]{}, err
	}
	return patch.Set(out), nil
}

func idOf[K entity.Kind](p *openapi_types.UUID) *entity.ID[K] {
	if p == nil {
		return nil
	}
	id := entity.NewID[K](*p)
	return &id
}

func int32Of(op errcode.Operation, name string, p *int) (*int32, error) {
	if p == nil {
		return nil, nil
	}
	n, err := user.Int32(op, name, *p)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func intOf(p *int32) *int {
	if p == nil {
		return nil
	}
	n := int(*p)
	return &n
}

func response(u user.User) gen.User {
	out := gen.User{
		Id:                       u.ID.UUID(),
		Username:                 u.Username,
		Email:                    u.Email,
		FullName:                 u.FullName,
		Description:              u.Description,
		IntegrationName:          u.IntegrationName,
		Role:                     gen.UserRole(u.Role),
		DomainId:                 u.DomainID.UUID(),
		ResourcePolicyId:         u.ResourcePolicyID.UUID(),
		StoragePolicyId:          u.StoragePolicyID.UUID(),
		IsActive:                 u.IsActive,
		EmailVerified:            u.EmailVerified,
		Container:                gen.UserContainer{Uid: intOf(u.ContainerUID), MainGid: intOf(u.ContainerMainGID)},
		Totp:                     gen.UserTotp{Activated: u.TOTP.Activated, ActivatedAt: u.TOTP.ActivatedAt},
		State:                    gen.UserState(u.State),
		CreatedAt:                u.CreatedAt,
		UpdatedAt:                u.UpdatedAt,
		ResourceGroupAssignments: []gen.UserResourceGroupAssignment{},
		StorageGroupAssignments:  []gen.UserStorageGroupAssignment{},
	}
	if u.StorageProfileID != nil {
		id := u.StorageProfileID.UUID()
		out.StorageProfileId = &id
	}
	if u.SessionProfileID != nil {
		id := u.SessionProfileID.UUID()
		out.SessionProfileId = &id
	}
	if u.Password != nil {
		out.Password = &gen.UserPassword{ChangeRequired: u.Password.ChangeRequired, ChangedAt: u.Password.ChangedAt}
	}
	if u.AllowedClientIPs != nil {
		ips := make([]string, len(u.AllowedClientIPs))
		for i, p := range u.AllowedClientIPs {
			ips[i] = p.String()
		}
		out.AllowedClientIps = &ips
	}
	if u.DesiredState != lifecycle.NoRequest {
		s := gen.UserDesiredState(u.DesiredState)
		out.DesiredState = &s
	}
	return out
}

func payload(res query.Partial[entity.UserID, user.User]) gen.PartialBulkUserPayload {
	out := gen.PartialBulkUserPayload{
		Successes: make([]gen.User, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, u := range res.Successes {
		out.Successes = append(out.Successes, response(u))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: userapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.UserOrderBy) ([]query.Order[user.OrderField], error) {
	out := make([]query.Order[user.OrderField], 0, len(keys))
	for _, k := range keys {
		var field user.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = user.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = user.OrderUpdatedAt, *k.UpdatedAt
		case k.Username != nil:
			field, dir = user.OrderUsername, *k.Username
		case k.Email != nil:
			field, dir = user.OrderEmail, *k.Email
		default:
			continue
		}
		d, err := direction(dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[user.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

// direction converts an order direction; a value that is not asc or desc is invalid input.
func direction(dir gen.OrderDirection) (query.Direction, error) {
	switch dir {
	case gen.Asc:
		return query.Asc, nil
	case gen.Desc:
		return query.Desc, nil
	}
	return query.Asc, userapi.InvalidFilter(fmt.Sprintf("%q is not an order direction", string(dir)))
}

// globalFilter converts the filter of the admin search. The filters on the relations of a
// user (domain, projects, roles, labels) and on the container account and the TOTP state have
// no counterpart in user.Filter, so a request that sets one is rejected rather than ignored.
func globalFilter(f gen.AdminUserFilter) (user.Filter, error) {
	if f.Domain != nil || f.Projects != nil || f.Roles != nil || f.Labels != nil || f.ContainerUid != nil ||
		f.ContainerMainGid != nil || f.TotpActivated != nil || f.TotpActivatedAt != nil || f.NeedPasswordChange != nil {
		return user.Filter{}, userapi.InvalidFilter("the filters on domain, projects, roles, labels, the container account, the TOTP state and needPasswordChange are not supported")
	}
	out, err := baseFilter(f)
	if err != nil {
		return user.Filter{}, err
	}
	if out.And, err = nested(f.AND); err != nil {
		return user.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return user.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return user.Filter{}, err
	}
	return out, nil
}

// nested converts the list of a nested filter; a nil list is nil.
func nested(list *[]gen.AdminUserFilter) ([]user.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]user.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// baseFilter converts the fields of the entity.
func baseFilter(f gen.AdminUserFilter) (user.Filter, error) {
	var out user.Filter
	var err error
	for _, m := range []struct {
		dst **query.StringFilter
		src *gen.StringFilter
	}{
		{&out.Username, f.Username}, {&out.Email, f.Email}, {&out.FullName, f.FullName},
		{&out.Description, f.Description}, {&out.IntegrationName, f.IntegrationName},
	} {
		if *m.dst, err = stringFilter(m.src); err != nil {
			return out, err
		}
	}
	out.EntityID, out.DomainID = uuidFilter(f.Id), uuidFilter(f.DomainId)
	out.ResourcePolicyID, out.StoragePolicyID = uuidFilter(f.ResourcePolicyId), uuidFilter(f.StoragePolicyId)
	out.StorageProfileID, out.SessionProfileID = uuidFilter(f.StorageProfileId), uuidFilter(f.SessionProfileId)
	out.IsActive, out.EmailVerified = f.IsActive, f.EmailVerified
	if s := f.Role; s != nil {
		if out.Role, err = enumFilter[gen.UserRole, user.Role](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.State; s != nil {
		if out.State, err = enumFilter[gen.UserState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = enumFilter[gen.UserDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	return out, nil
}

// validEnum is a generated enum type: the request validation does not check its values.
type validEnum interface {
	~string
	Valid() bool
}

// enumFilter converts the operators of a generated enum filter to the filter of the
// domain type D. A value that is not a member of the enum is invalid input.
func enumFilter[G validEnum, D ~string](equals, notEquals *G, in, notIn *[]G) (*query.EnumFilter[D], error) {
	out := &query.EnumFilter[D]{}
	one := func(v *G) (*D, error) {
		if v == nil {
			return nil, nil
		}
		if !(*v).Valid() {
			return nil, userapi.InvalidFilter(fmt.Sprintf("%q is not a value of the enum", string(*v)))
		}
		c := D(*v)
		return &c, nil
	}
	many := func(vs *[]G) ([]D, error) {
		if vs == nil {
			return nil, nil
		}
		out := make([]D, len(*vs))
		for i, v := range *vs {
			c, err := one(&v)
			if err != nil {
				return nil, err
			}
			out[i] = *c
		}
		return out, nil
	}
	var err error
	if out.Equals, err = one(equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(notEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(in); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(notIn); err != nil {
		return nil, err
	}
	return out, nil
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	out := &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals}
	if f.In != nil {
		out.In = *f.In
	}
	if f.NotIn != nil {
		out.NotIn = *f.NotIn
	}
	return out
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

// stringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func stringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
	if f == nil {
		return nil, nil
	}
	if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
		return nil, userapi.InvalidFilter(userapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}
