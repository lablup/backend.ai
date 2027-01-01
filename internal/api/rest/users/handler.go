package usersrest

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"

	"github.com/google/uuid"
	"github.com/oapi-codegen/runtime"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/users/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops     userapi.Ops
	storage StorageAssignments
	export  *exportapi.Exporter
}

// Stores are what the routes of the tag read: the Ops of the entity and the storage group
// assignments.
type Stores struct {
	Ops     userapi.Ops
	Storage StorageAssignments
	// Export holds the limits of the CSV exports.
	Export *exportapi.Exporter
}

// StorageAssignments reads the storage group assignments of each user, for the field of the
// response that lists them.
type StorageAssignments interface {
	UserAssignmentLists(ctx context.Context, ids []entity.UserID) (query.Partial[entity.UserID, storagegroup.UserAssignmentList], error)
}

// Renderer renders a user as the JSON of the User schema, with its assignments, for a tag whose
// response is a user.
type Renderer struct {
	h *Handler
}

// NewRenderer returns the Renderer of stores.
func NewRenderer(stores Stores) Renderer {
	return Renderer{h: &Handler{ops: stores.Ops, storage: stores.Storage, export: stores.Export}}
}

// UserJSON returns the JSON of u. As after a write, a user whose assignments are not readable has
// empty lists.
func (r Renderer) UserJSON(ctx context.Context, u user.User) ([]byte, error) {
	out, err := r.h.respond(ctx, u, false)
	if err != nil {
		return nil, err
	}
	return runtime.JSONMarshal(out)
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, stores Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Ops, storage: stores.Storage, export: stores.Export}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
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
	out, err := h.respond(ctx, u, false)
	if err != nil {
		return nil, err
	}
	return gen.CreateUser201JSONResponse(out), nil
}

// GetUser reads one user.
func (h *Handler) GetUser(ctx context.Context, req gen.GetUserRequestObject) (gen.GetUserResponseObject, error) {
	u, err := h.ops.Get(ctx, userID(req.UserId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, u, true)
	if err != nil {
		return nil, err
	}
	return gen.GetUser200JSONResponse(out), nil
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
	out, err := h.page(ctx, res)
	if err != nil {
		return nil, err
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
	out, err := h.respond(ctx, u, false)
	if err != nil {
		return nil, err
	}
	return gen.UpdateUser200JSONResponse(out), nil
}

// DeleteUser soft deletes a user.
func (h *Handler) DeleteUser(ctx context.Context, req gen.DeleteUserRequestObject) (gen.DeleteUserResponseObject, error) {
	u, err := h.ops.SoftDelete(ctx, userID(req.UserId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, u, false)
	if err != nil {
		return nil, err
	}
	return gen.DeleteUser200JSONResponse(out), nil
}

// RestoreUser restores a soft deleted user.
func (h *Handler) RestoreUser(ctx context.Context, req gen.RestoreUserRequestObject) (gen.RestoreUserResponseObject, error) {
	u, err := h.ops.Restore(ctx, userID(req.UserId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, u, false)
	if err != nil {
		return nil, err
	}
	return gen.RestoreUser200JSONResponse(out), nil
}

// PurgeUser requests the permanent deletion of a soft deleted user.
func (h *Handler) PurgeUser(ctx context.Context, req gen.PurgeUserRequestObject) (gen.PurgeUserResponseObject, error) {
	u, err := h.ops.Purge(ctx, userID(req.UserId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, u, false)
	if err != nil {
		return nil, err
	}
	return gen.PurgeUser202JSONResponse(out), nil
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
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateUser200JSONResponse(out), nil
}

// PartialBulkDeleteUser soft deletes each user of the ids.
func (h *Handler) PartialBulkDeleteUser(ctx context.Context, req gen.PartialBulkDeleteUserRequestObject) (gen.PartialBulkDeleteUserResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, userIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteUser200JSONResponse(out), nil
}

// PartialBulkRestoreUser restores each user of the ids.
func (h *Handler) PartialBulkRestoreUser(ctx context.Context, req gen.PartialBulkRestoreUserRequestObject) (gen.PartialBulkRestoreUserResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, userIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreUser200JSONResponse(out), nil
}

// PartialBulkPurgeUser requests the permanent deletion of each user of the ids.
func (h *Handler) PartialBulkPurgeUser(ctx context.Context, req gen.PartialBulkPurgeUserRequestObject) (gen.PartialBulkPurgeUserResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, userIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeUser202JSONResponse(out), nil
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
	out, err := h.respond(ctx, u, true)
	if err != nil {
		return nil, err
	}
	return gen.GetMyUser200JSONResponse(out), nil
}

// AdminAggregateUsers computes the values of the users in total and for each group.
func (h *Handler) AdminAggregateUsers(ctx context.Context, req gen.AdminAggregateUsersRequestObject) (gen.AdminAggregateUsersResponseObject, error) {
	var in user.AggregateInput
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		var err error
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.GroupBy, err = aggregateGroups(b.GroupBy); err != nil {
			return nil, err
		}
		if b.OrderBy != nil {
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateUsers200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// UpdateMyUser changes the fields of the user the request runs as.
func (h *Handler) UpdateMyUser(ctx context.Context, req gen.UpdateMyUserRequestObject) (gen.UpdateMyUserResponseObject, error) {
	b := req.Body
	in := user.MyUpdateInput{FullName: b.FullName, Force: b.Force != nil && *b.Force}
	switch {
	case b.AllowedClientIps.IsNull():
		in.AllowedClientIPs = patch.Null[[]netip.Prefix]()
	case !b.AllowedClientIps.IsOmitted():
		v, _ := b.AllowedClientIps.Get()
		ips, err := prefixes(v, errcode.Update)
		if err != nil {
			return nil, err
		}
		in.AllowedClientIPs = patch.Set(ips)
	}
	u, err := h.ops.UpdateMy(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, u, false)
	if err != nil {
		return nil, err
	}
	return gen.UpdateMyUser200JSONResponse(out), nil
}

// GetMyClientIp reads the client IP of the request.
func (h *Handler) GetMyClientIp(ctx context.Context, _ gen.GetMyClientIpRequestObject) (gen.GetMyClientIpResponseObject, error) {
	ip, ok := requestctx.ClientIPFrom(ctx)
	if !ok {
		return nil, errcode.NewEntity(user.Type(), errcode.Read, errcode.Internal).WithMsg("the address of the request is unknown")
	}
	return gen.GetMyClientIp200JSONResponse(gen.MyClientIp{ClientIp: ip.String()}), nil
}

// PartialBulkCreateUser creates each user of the items. The users that were created are listed
// with their assignments, and each item that was not is in failed with its position.
func (h *Handler) PartialBulkCreateUser(ctx context.Context, req gen.PartialBulkCreateUserRequestObject) (gen.PartialBulkCreateUserResponseObject, error) {
	items := make([]user.CreateInput, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := createInput(it)
		if err != nil {
			return nil, err
		}
		items[i] = in
	}
	res, err := h.ops.PartialBulkCreate(ctx, items)
	if err != nil {
		return nil, err
	}
	succ, err := h.responses(ctx, res.Successes, false)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkCreateUserPayload{Successes: succ, Failed: make([]gen.PartialBulkCreateFailure, 0, len(res.Failed))}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkCreateFailure{Index: f.ID, Message: userapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkCreateUser200JSONResponse(out), nil
}

// ScopedSearchUsers reads one page of the users of the scopes.
func (h *Handler) ScopedSearchUsers(ctx context.Context, req gen.ScopedSearchUsersRequestObject) (gen.ScopedSearchUsersResponseObject, error) {
	b := req.Body
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := user.SearchInput{Page: page}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes(b.Scope), in)
	if err != nil {
		return nil, err
	}
	out, err := h.page(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchUsers200JSONResponse(out), nil
}

// AdminSearchUsersCursor reads the users after a cursor.
func (h *Handler) AdminSearchUsersCursor(ctx context.Context, req gen.AdminSearchUsersCursorRequestObject) (gen.AdminSearchUsersCursorResponseObject, error) {
	var in user.CursorInput
	if b := req.Body; b != nil {
		in.First, in.After = b.Limit, b.After
		if b.Filter != nil {
			f, err := globalFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
	}
	page, err := h.ops.GlobalCursorSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	users := make([]user.User, len(page.Items))
	for i, it := range page.Items {
		users[i] = it.User
	}
	nodes, err := h.responses(ctx, users, true)
	if err != nil {
		return nil, err
	}
	out := gen.UserConnection{Edges: make([]gen.UserEdge, len(page.Items)), PageInfo: gen.PageInfo{HasNextPage: page.HasNext}}
	for i, it := range page.Items {
		out.Edges[i] = gen.UserEdge{Cursor: it.Cursor, Node: nodes[i]}
	}
	if n := len(page.Items); n > 0 {
		out.PageInfo.StartCursor = &page.Items[0].Cursor
		out.PageInfo.EndCursor = &page.Items[n-1].Cursor
	}
	return gen.AdminSearchUsersCursor200JSONResponse(out), nil
}

// scopes converts the scope of a scoped search.
func scopes(s gen.UserScope) []user.Scope {
	var out []user.Scope
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out = append(out, user.DomainScope(entity.NewID[entity.DomainKind](id)))
		}
	}
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out = append(out, user.ProjectScope(entity.NewID[entity.ProjectKind](id)))
		}
	}
	if s.RoleIds != nil {
		for _, id := range *s.RoleIds {
			out = append(out, user.RoleScope(entity.NewID[entity.RoleKind](id)))
		}
	}
	return out
}

func createInput(b gen.CreateUserInput) (user.CreateInput, error) {
	in := user.CreateInput{
		DomainID:               entity.NewID[entity.DomainKind](b.DomainId),
		Email:                  b.Email,
		Username:               b.Username,
		Password:               b.Password,
		IsActive:               b.IsActive,
		EmailVerified:          b.EmailVerified,
		EmailOwnershipVerified: b.EmailOwnershipVerified,
		NeedPasswordChg:        b.NeedPasswordChange,
		FullName:               b.FullName,
		Description:            b.Description,
		IntegrationName:        b.IntegrationName,
		ResourcePolicyID:       idOf[entity.ResourcePolicyKind](b.ResourcePolicyId),
		StoragePolicyID:        idOf[entity.StoragePolicyKind](b.StoragePolicyId),
		StorageProfileID:       idOf[entity.StorageProfileKind](b.StorageProfileId),
		SessionProfileID:       idOf[entity.SessionProfileKind](b.SessionProfileId),
	}
	var err error
	if in.ContainerUID, err = int32Of(errcode.Create, "containerUid", b.ContainerUid); err != nil {
		return user.CreateInput{}, err
	}
	if in.ContainerMainGID, err = int32Of(errcode.Create, "containerMainGid", b.ContainerMainGid); err != nil {
		return user.CreateInput{}, err
	}
	if b.Role != nil {
		r := user.Role(*b.Role)
		in.Role = &r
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
		Email:                  setPtr(b.Email),
		Username:               setPtr(b.Username),
		Password:               setPtr(b.Password),
		IsActive:               setPtr(b.IsActive),
		EmailVerified:          setPtr(b.EmailVerified),
		EmailOwnershipVerified: setPtr(b.EmailOwnershipVerified),
		NeedPasswordChg:        setPtr(b.NeedPasswordChange),
		FullName:               b.FullName,
		Description:            b.Description,
		IntegrationName:        b.IntegrationName,
		DomainID:               setID[entity.DomainKind](b.DomainId),
		ResourcePolicyID:       setID[entity.ResourcePolicyKind](b.ResourcePolicyId),
		StoragePolicyID:        setID[entity.StoragePolicyKind](b.StoragePolicyId),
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
		EmailOwnershipVerified:   u.EmailOwnershipVerified,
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

func (h *Handler) payload(ctx context.Context, res query.Partial[entity.UserID, user.User]) (gen.PartialBulkUserPayload, error) {
	succ, err := h.responses(ctx, res.Successes, false)
	if err != nil {
		return gen.PartialBulkUserPayload{}, err
	}
	out := gen.PartialBulkUserPayload{Successes: succ, Failed: make([]gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: userapi.FailureMessage(f.Err)})
	}
	return out, nil
}

// page converts one page of a search.
func (h *Handler) page(ctx context.Context, res query.Result[user.User]) (gen.UserPage, error) {
	items, err := h.responses(ctx, res.Items, true)
	if err != nil {
		return gen.UserPage{}, err
	}
	return gen.UserPage{Items: items, TotalCount: res.Total}, nil
}

// respond converts one user with its assignments. strict is as in responses.
func (h *Handler) respond(ctx context.Context, u user.User, strict bool) (gen.User, error) {
	out, err := h.responses(ctx, []user.User{u}, strict)
	if err != nil {
		return gen.User{}, err
	}
	return out[0], nil
}

// responses converts the users with their resource group and storage group assignments, read
// with one query each for all the users. A user whose assignments are not readable is an
// error when strict (a read) and has empty lists otherwise (a write has done its work).
func (h *Handler) responses(ctx context.Context, users []user.User, strict bool) ([]gen.User, error) {
	out := make([]gen.User, len(users))
	if len(users) == 0 {
		return out, nil
	}
	ids := make([]entity.UserID, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	resource, err := h.ops.ResourceGroupAssignmentLists(ctx, ids)
	if err != nil {
		return nil, err
	}
	storage, err := h.storage.UserAssignmentLists(ctx, ids)
	if err != nil {
		return nil, err
	}
	if strict {
		for _, f := range resource.Failed {
			return nil, f.Err
		}
		for _, f := range storage.Failed {
			return nil, f.Err
		}
	}
	resourceOf := make(map[entity.UserID][]gen.UserResourceGroupAssignment, len(ids))
	for _, l := range resource.Successes {
		items := make([]gen.UserResourceGroupAssignment, len(l.Items))
		for i, a := range l.Items {
			items[i] = gen.UserResourceGroupAssignment{
				UserId: a.ScopeID.UUID(), ResourceGroupId: a.ResourceGroupID.UUID(),
				ResourcePolicyId: uuidOf(a.ResourcePolicyID), SessionProfileId: uuidOf(a.SessionProfileID),
				CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
			}
		}
		resourceOf[l.UserID] = items
	}
	storageOf := make(map[entity.UserID][]gen.UserStorageGroupAssignment, len(ids))
	for _, l := range storage.Successes {
		items := make([]gen.UserStorageGroupAssignment, len(l.Items))
		for i, a := range l.Items {
			items[i] = gen.UserStorageGroupAssignment{
				UserId: a.UserID.UUID(), StorageGroupId: a.StorageGroupID.UUID(),
				StoragePolicyId: uuidOf(a.StoragePolicyID), StorageProfileId: uuidOf(a.StorageProfileID),
				CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
			}
		}
		storageOf[l.UserID] = items
	}
	for i, u := range users {
		out[i] = response(u)
		out[i].ResourceGroupAssignments = nonNil(resourceOf[u.ID])
		out[i].StorageGroupAssignments = nonNil(storageOf[u.ID])
	}
	return out, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func uuidOf[K entity.Kind](id *entity.ID[K]) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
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
		d, err := restfilter.Direction(userapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[user.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

// globalFilter converts the filter of the admin search.
func globalFilter(f gen.AdminUserFilter) (user.Filter, error) {
	out, err := baseFilter(f)
	if err != nil {
		return user.Filter{}, err
	}
	if err = relationFilters(&out, f); err != nil {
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
	out.Username, out.Email = restfilter.String((*restfilter.StringInput)(f.Username)), restfilter.String((*restfilter.StringInput)(f.Email))
	out.FullName, out.Description = restfilter.String((*restfilter.StringInput)(f.FullName)), restfilter.String((*restfilter.StringInput)(f.Description))
	out.IntegrationName = restfilter.String((*restfilter.StringInput)(f.IntegrationName))
	out.EntityID, out.DomainID = restfilter.UUID((*restfilter.UUIDInput)(f.Id)), restfilter.UUID((*restfilter.UUIDInput)(f.DomainId))
	out.ResourcePolicyID, out.StoragePolicyID = restfilter.UUID((*restfilter.UUIDInput)(f.ResourcePolicyId)), restfilter.UUID((*restfilter.UUIDInput)(f.StoragePolicyId))
	out.StorageProfileID, out.SessionProfileID = restfilter.UUID((*restfilter.UUIDInput)(f.StorageProfileId)), restfilter.UUID((*restfilter.UUIDInput)(f.SessionProfileId))
	out.IsActive, out.EmailVerified = f.IsActive, f.EmailVerified
	out.NeedPasswordChange, out.TOTPActivated = f.NeedPasswordChange, f.TotpActivated
	out.TOTPActivatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.TotpActivatedAt))
	out.ContainerUID, out.ContainerMainGid = restfilter.Int((*restfilter.IntInput)(f.ContainerUid)), restfilter.Int((*restfilter.IntInput)(f.ContainerMainGid))
	if out.Role, err = restfilter.EnumFilter[gen.UserRole, user.Role](userapi.InvalidFilter, (*restfilter.EnumInput[gen.UserRole])(f.Role)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.UserState, lifecycle.State](userapi.InvalidFilter, (*restfilter.EnumInput[gen.UserState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.UserDesiredState, lifecycle.DesiredState](userapi.InvalidFilter, (*restfilter.EnumInput[gen.UserDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}

// scopedFilter converts the filter of the scoped search. It has the fields of the admin
// filter, so it is copied onto one and converted by globalFilter.
func scopedFilter(f gen.ScopedUserFilter) (user.Filter, error) {
	return globalFilter(adminOfScoped(f))
}

func adminOfScoped(f gen.ScopedUserFilter) gen.AdminUserFilter {
	out := gen.AdminUserFilter{
		ContainerMainGid:   f.ContainerMainGid,
		ContainerUid:       f.ContainerUid,
		CreatedAt:          f.CreatedAt,
		Description:        f.Description,
		DesiredState:       f.DesiredState,
		Domain:             f.Domain,
		DomainId:           f.DomainId,
		Email:              f.Email,
		EmailVerified:      f.EmailVerified,
		FullName:           f.FullName,
		Id:                 f.Id,
		IntegrationName:    f.IntegrationName,
		IsActive:           f.IsActive,
		Labels:             f.Labels,
		NeedPasswordChange: f.NeedPasswordChange,
		Projects:           f.Projects,
		ResourcePolicyId:   f.ResourcePolicyId,
		Role:               f.Role,
		Roles:              f.Roles,
		SessionProfileId:   f.SessionProfileId,
		State:              f.State,
		StoragePolicyId:    f.StoragePolicyId,
		StorageProfileId:   f.StorageProfileId,
		TotpActivated:      f.TotpActivated,
		TotpActivatedAt:    f.TotpActivatedAt,
		UpdatedAt:          f.UpdatedAt,
		Username:           f.Username,
	}
	out.AND, out.OR, out.NOT = adminOfScopedList(f.AND), adminOfScopedList(f.OR), adminOfScopedList(f.NOT)
	return out
}

func adminOfScopedList(list *[]gen.ScopedUserFilter) *[]gen.AdminUserFilter {
	if list == nil {
		return nil
	}
	out := make([]gen.AdminUserFilter, len(*list))
	for i, f := range *list {
		out[i] = adminOfScoped(f)
	}
	return &out
}
