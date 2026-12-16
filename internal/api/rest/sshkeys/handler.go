package sshkeysrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/sshkeys/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sshkeyapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops sshkeyapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops sshkeyapi.Ops, v *validate.Validator) {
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

// CreateSshKey registers a public key of a user.
func (h *Handler) CreateSshKey(ctx context.Context, req gen.CreateSshKeyRequestObject) (gen.CreateSshKeyResponseObject, error) {
	k, err := h.ops.Create(ctx, sshkey.CreateInput{UserID: entity.NewID[entity.UserKind](req.Body.UserId), PublicKey: req.Body.PublicKey})
	if err != nil {
		return nil, err
	}
	return gen.CreateSshKey201JSONResponse(response(k)), nil
}

// CreateMySshKey registers a public key of the caller.
func (h *Handler) CreateMySshKey(ctx context.Context, req gen.CreateMySshKeyRequestObject) (gen.CreateMySshKeyResponseObject, error) {
	k, err := h.ops.CreateMy(ctx, req.Body.PublicKey)
	if err != nil {
		return nil, err
	}
	return gen.CreateMySshKey201JSONResponse(response(k)), nil
}

// GetSSHKey reads one key.
func (h *Handler) GetSSHKey(ctx context.Context, req gen.GetSSHKeyRequestObject) (gen.GetSSHKeyResponseObject, error) {
	k, err := h.ops.Get(ctx, keyID(req.SshKeyId))
	if err != nil {
		return nil, err
	}
	return gen.GetSSHKey200JSONResponse(response(k)), nil
}

// UpdateSshKey makes a key the default of its user.
func (h *Handler) UpdateSshKey(ctx context.Context, req gen.UpdateSshKeyRequestObject) (gen.UpdateSshKeyResponseObject, error) {
	k, err := h.ops.Update(ctx, keyID(req.SshKeyId))
	if err != nil {
		return nil, err
	}
	return gen.UpdateSshKey200JSONResponse(response(k)), nil
}

// PurgeSshKey deletes a key.
func (h *Handler) PurgeSshKey(ctx context.Context, req gen.PurgeSshKeyRequestObject) (gen.PurgeSshKeyResponseObject, error) {
	k, err := h.ops.Purge(ctx, keyID(req.SshKeyId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeSshKey200JSONResponse(response(k)), nil
}

// PartialBulkPurgeSshKey deletes each key of the ids.
func (h *Handler) PartialBulkPurgeSshKey(ctx context.Context, req gen.PartialBulkPurgeSshKeyRequestObject) (gen.PartialBulkPurgeSshKeyResponseObject, error) {
	ids := make([]entity.SSHKeyID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = keyID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkSSHKeyPayload{
		Successes: make([]gen.SSHKey, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, k := range res.Successes {
		out.Successes = append(out.Successes, response(k))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: sshkeyapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkPurgeSshKey200JSONResponse(out), nil
}

// ScopedSearchSSHKeys reads one page of the keys of the users of the scope.
func (h *Handler) ScopedSearchSSHKeys(ctx context.Context, req gen.ScopedSearchSSHKeysRequestObject) (gen.ScopedSearchSSHKeysResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	users := make([]entity.UserID, len(b.Scope.UserIds))
	for i, id := range b.Scope.UserIds {
		users[i] = entity.NewID[entity.UserKind](id)
	}
	res, err := h.ops.ScopedSearch(ctx, sshkey.ScopedSearchInput{UserIDs: users, SearchInput: in})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchSSHKeys200JSONResponse(page(res)), nil
}

// MySearchSSHKeys reads one page of the keys of the caller.
func (h *Handler) MySearchSSHKeys(ctx context.Context, req gen.MySearchSSHKeysRequestObject) (gen.MySearchSSHKeysResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchSSHKeys200JSONResponse(page(res)), nil
}

func keyID(id openapi_types.UUID) entity.SSHKeyID { return entity.NewFieldID[entity.SSHKeyKind](id) }

func searchInput(limit, offset *int, order *[]gen.SSHKeyOrderBy, filter *gen.ScopedSSHKeyFilter) (sshkey.SearchInput, error) {
	var in sshkey.SearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: limit, Offset: offset}).Page(); err != nil {
		return in, err
	}
	if filter != nil {
		if in.Filter, err = scopedFilter(*filter); err != nil {
			return in, err
		}
	}
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(k sshkey.SSHKey) gen.SSHKey {
	return gen.SSHKey{
		Id: k.ID.UUID(), UserId: k.UserID.UUID(), PublicKey: k.PublicKey, IsDefault: k.IsDefault,
		CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
}

func page(res query.Result[sshkey.SSHKey]) gen.SSHKeyPage {
	out := gen.SSHKeyPage{Items: make([]gen.SSHKey, 0, len(res.Items)), TotalCount: res.Total}
	for _, k := range res.Items {
		out.Items = append(out.Items, response(k))
	}
	return out
}

func orders(keys []gen.SSHKeyOrderBy) ([]query.Order[sshkey.OrderField], error) {
	out := make([]query.Order[sshkey.OrderField], 0, len(keys))
	for _, k := range keys {
		var field sshkey.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = sshkey.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = sshkey.OrderUpdatedAt, *k.UpdatedAt
		default:
			continue
		}
		d, err := restfilter.Direction(sshkeyapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[sshkey.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func scopedFilter(f gen.ScopedSSHKeyFilter) (sshkey.Filter, error) {
	out := sshkey.Filter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), UserID: restfilter.UUID((*restfilter.UUIDInput)(f.UserId)),
		IsDefault: f.IsDefault, CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT)
	return out, err
}

func nested(list *[]gen.ScopedSSHKeyFilter) ([]sshkey.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]sshkey.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
