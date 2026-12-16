package credentialsrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/credentials/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops   registryapi.CredentialOps
	check registryapi.CredentialCheckOps
}

// Ops are the operations the routes of the tag call: the credential and its check.
type Ops struct {
	Credentials registryapi.CredentialOps
	Check       registryapi.CredentialCheckOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops.Credentials, check: ops.Check}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// CreateCredential creates a credential. With no scope the credential is global.
func (h *Handler) CreateCredential(ctx context.Context, req gen.CreateCredentialRequestObject) (gen.CreateCredentialResponseObject, error) {
	b := req.Body
	secret, err := rawOf(errcode.Create, "secret", &b.Secret)
	if err != nil {
		return nil, err
	}
	settings, err := rawOf(errcode.Create, "settings", b.Settings)
	if err != nil {
		return nil, err
	}
	in := credential.CreateInput{Name: b.Name, Type: b.Type, Settings: settings, Secret: secret}
	if b.Scope != nil {
		scope, err := scopeOf(errcode.Create, *b.Scope)
		if err != nil {
			return nil, err
		}
		in.Scope = &scope
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateCredential201JSONResponse(response(v)), nil
}

// GetCredential reads one credential, without the secret.
func (h *Handler) GetCredential(ctx context.Context, req gen.GetCredentialRequestObject) (gen.GetCredentialResponseObject, error) {
	v, err := h.ops.Get(ctx, credentialID(req.CredentialId))
	if err != nil {
		return nil, err
	}
	return gen.GetCredential200JSONResponse(response(v)), nil
}

// UpdateCredential changes the fields sent.
func (h *Handler) UpdateCredential(ctx context.Context, req gen.UpdateCredentialRequestObject) (gen.UpdateCredentialResponseObject, error) {
	b := req.Body
	var in credential.UpdateInput
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	settings, err := rawOf(errcode.Update, "settings", b.Settings)
	if err != nil {
		return nil, err
	}
	if settings != nil {
		in.Settings = patch.Set(settings)
	}
	if in.Secret, err = rawOf(errcode.Update, "secret", b.Secret); err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, credentialID(req.CredentialId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateCredential200JSONResponse(response(v)), nil
}

// PurgeCredential requests the permanent deletion of a credential.
func (h *Handler) PurgeCredential(ctx context.Context, req gen.PurgeCredentialRequestObject) (gen.PurgeCredentialResponseObject, error) {
	v, err := h.ops.Purge(ctx, credentialID(req.CredentialId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeCredential202JSONResponse(response(v)), nil
}

// PartialBulkPurgeCredential requests the permanent deletion of each credential of the ids.
func (h *Handler) PartialBulkPurgeCredential(ctx context.Context, req gen.PartialBulkPurgeCredentialRequestObject) (gen.PartialBulkPurgeCredentialResponseObject, error) {
	ids := make([]entity.CredentialID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = credentialID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkCredentialPayload{
		Successes: make([]gen.Credential, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: registryapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkPurgeCredential202JSONResponse(out), nil
}

// ScopedSearchCredentials reads one page of the credentials the scope owns.
func (h *Handler) ScopedSearchCredentials(ctx context.Context, req gen.ScopedSearchCredentialsRequestObject) (gen.ScopedSearchCredentialsResponseObject, error) {
	b := req.Body
	scope, err := scopeOf(errcode.Search, *b.Scope)
	if err != nil {
		return nil, err
	}
	var in credential.SearchInput
	if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
		return nil, err
	}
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
	res, err := h.ops.ScopedSearch(ctx, []credential.Scope{scope}, in)
	if err != nil {
		return nil, err
	}
	out := gen.CredentialPage{Items: make([]gen.Credential, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.ScopedSearchCredentials200JSONResponse(out), nil
}

// ListCredentialTypes lists the credential kinds with the shape of their values.
func (h *Handler) ListCredentialTypes(ctx context.Context, _ gen.ListCredentialTypesRequestObject) (gen.ListCredentialTypesResponseObject, error) {
	types, err := h.ops.Types(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.CredentialTypes{Items: make([]gen.CredentialType, len(types))}
	for i, t := range types {
		out.Items[i] = gen.CredentialType{Name: t.Name, SettingsSchema: t.SettingsSchema, SecretSchema: t.SecretSchema, SecretFields: t.SecretFields}
	}
	return gen.ListCredentialTypes200JSONResponse(out), nil
}

// CheckCredential asks the registry which namespaces the login of the credential reaches and
// replaces its access relation with the answer.
func (h *Handler) CheckCredential(ctx context.Context, req gen.CheckCredentialRequestObject) (gen.CheckCredentialResponseObject, error) {
	v, err := h.check.Check(ctx, credentialID(req.CredentialId))
	if err != nil {
		return nil, err
	}
	return gen.CheckCredential200JSONResponse(response(v)), nil
}

// LinkCredentialContainerRegistry lets a credential serve a server.
func (h *Handler) LinkCredentialContainerRegistry(ctx context.Context, req gen.LinkCredentialContainerRegistryRequestObject) (gen.LinkCredentialContainerRegistryResponseObject, error) {
	l, err := h.ops.Link(ctx, linkOf(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkCredentialContainerRegistry200JSONResponse{CredentialId: l.CredentialID.UUID(), ContainerRegistryId: l.RegistryID.UUID()}, nil
}

// UnlinkCredentialContainerRegistry stops a credential from serving a server.
func (h *Handler) UnlinkCredentialContainerRegistry(ctx context.Context, req gen.UnlinkCredentialContainerRegistryRequestObject) (gen.UnlinkCredentialContainerRegistryResponseObject, error) {
	l, err := h.ops.Unlink(ctx, linkOf(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkCredentialContainerRegistry200JSONResponse{CredentialId: l.CredentialID.UUID(), ContainerRegistryId: l.RegistryID.UUID()}, nil
}

func linkOf(b gen.CredentialContainerRegistryPairInput) credential.Link {
	return credential.Link{CredentialID: credentialID(b.CredentialId), RegistryID: entity.NewID[entity.ContainerRegistryKind](b.ContainerRegistryId)}
}

func credentialID(id openapi_types.UUID) entity.CredentialID {
	return entity.NewID[entity.CredentialKind](id)
}

// rawOf converts a JSON value of a body to its bytes. A value left out is nil.
func rawOf(op errcode.Operation, name string, v *gen.JSON) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(*v)
	if err != nil {
		return nil, registryapi.CredentialInvalidInput(op, name+" is not valid JSON")
	}
	return raw, nil
}

// scopeOf converts the scope of a body. The request validation guarantees exactly one id.
func scopeOf(op errcode.Operation, s gen.CredentialScope) (credential.Scope, error) {
	switch {
	case s.DomainId != nil:
		return credential.DomainScope(entity.NewID[entity.DomainKind](*s.DomainId)), nil
	case s.ProjectId != nil:
		return credential.ProjectScope(entity.NewID[entity.ProjectKind](*s.ProjectId)), nil
	case s.UserId != nil:
		return credential.UserScope(entity.NewID[entity.UserKind](*s.UserId)), nil
	}
	return credential.Scope{}, registryapi.CredentialInvalidInput(op, "the scope names no domain, no project and no user")
}

func response(v credential.Credential) gen.Credential {
	out := gen.Credential{
		Id:           v.ID.UUID(),
		Name:         v.Name,
		Type:         v.Type,
		Settings:     v.Settings.JSON(),
		SecretFields: v.SecretFields,
		State:        gen.CredentialState(v.State),
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
	if out.SecretFields == nil {
		out.SecretFields = []string{}
	}
	if v.RegistryID != nil {
		id := v.RegistryID.UUID()
		out.RegistryId = &id
	}
	if v.DesiredState != lifecycle.NoRequest {
		s := gen.CredentialDesiredState(v.DesiredState)
		out.DesiredState = &s
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.CredentialOrderBy) ([]query.Order[credential.OrderField], error) {
	out := make([]query.Order[credential.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field credential.OrderField
			dir   *gen.OrderDirection
		}{
			{credential.OrderCreatedAt, k.CreatedAt}, {credential.OrderUpdatedAt, k.UpdatedAt},
			{credential.OrderName, k.Name}, {credential.OrderType, k.Type},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(registryapi.CredentialInvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[credential.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
