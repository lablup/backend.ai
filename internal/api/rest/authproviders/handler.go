package authprovidersrest

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/authproviderapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/authproviders/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops    authproviderapi.Ops
	tester authproviderapi.Tester
}

// Deps are the operations the tag calls.
type Deps struct {
	Ops    authproviderapi.Ops
	Tester authproviderapi.Tester
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, d Deps, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: d.Ops, tester: d.Tester}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateAuthProvider creates a login method instance.
func (h *Handler) AdminCreateAuthProvider(ctx context.Context, req gen.AdminCreateAuthProviderRequestObject) (gen.AdminCreateAuthProviderResponseObject, error) {
	b := req.Body
	settings, err := jsonOf(errcode.Create, "settings", b.Settings)
	if err != nil {
		return nil, err
	}
	in := authprovider.CreateInput{
		Slug: b.Slug, Kind: b.Kind, Name: b.Name, Enabled: b.Enabled, Settings: settings,
		GroupClaim: b.GroupClaim,
	}
	if b.Secret != nil {
		if in.Secret, err = jsonOf(errcode.Create, "secret", *b.Secret); err != nil {
			return nil, err
		}
	}
	if b.Rank != nil {
		in.Rank = *b.Rank
	}
	if b.Provisioning != nil {
		in.Provisioning = string(*b.Provisioning)
	}
	if b.RoleCap != nil {
		in.RoleCap = string(*b.RoleCap)
	}
	if b.CreateRole != nil {
		role := string(*b.CreateRole)
		in.CreateRole = &role
	}
	in.RequireApproval = deref(b.RequireApproval)
	in.RequireSecondFactor = deref(b.RequireSecondFactor)
	in.TrustEmail = deref(b.TrustEmail)
	in.AllowedACRs = deref(b.AllowedAcrs)
	in.EmailDomains = deref(b.EmailDomains)
	if in.CreateDomainID, err = optionalID[entity.DomainKind](errcode.Create, "create_domain_id", b.CreateDomainId); err != nil {
		return nil, err
	}
	if in.CreateResourcePolicyID, err = optionalID[entity.ResourcePolicyKind](errcode.Create, "create_resource_policy_id", b.CreateResourcePolicyId); err != nil {
		return nil, err
	}
	in.GroupProjects = groupProjects(deref(b.GroupProjects))
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateAuthProvider201JSONResponse(response(v)), nil
}

// GetAuthProvider reads one login method instance.
func (h *Handler) GetAuthProvider(ctx context.Context, req gen.GetAuthProviderRequestObject) (gen.GetAuthProviderResponseObject, error) {
	v, err := h.ops.Get(ctx, instanceID(req.AuthProviderId))
	if err != nil {
		return nil, err
	}
	return gen.GetAuthProvider200JSONResponse(response(v)), nil
}

// UpdateAuthProvider changes the fields sent.
func (h *Handler) UpdateAuthProvider(ctx context.Context, req gen.UpdateAuthProviderRequestObject) (gen.UpdateAuthProviderResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, instanceID(req.AuthProviderId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateAuthProvider200JSONResponse(response(v)), nil
}

// PartialBulkUpdateAuthProvider updates each instance of the items.
func (h *Handler) PartialBulkUpdateAuthProvider(ctx context.Context, req gen.PartialBulkUpdateAuthProviderRequestObject) (gen.PartialBulkUpdateAuthProviderResponseObject, error) {
	items := make([]authprovider.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = authprovider.UpdateItem{ID: instanceID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateAuthProvider200JSONResponse(payload(res)), nil
}

// PurgeAuthProvider deletes an instance in the request. The built-in password instance and an
// instance that external accounts are linked to are a conflict.
func (h *Handler) PurgeAuthProvider(ctx context.Context, req gen.PurgeAuthProviderRequestObject) (gen.PurgeAuthProviderResponseObject, error) {
	v, err := h.ops.Purge(ctx, instanceID(req.AuthProviderId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeAuthProvider200JSONResponse(response(v)), nil
}

// PartialBulkPurgeAuthProvider purges each instance of the ids.
func (h *Handler) PartialBulkPurgeAuthProvider(ctx context.Context, req gen.PartialBulkPurgeAuthProviderRequestObject) (gen.PartialBulkPurgeAuthProviderResponseObject, error) {
	ids := make([]entity.AuthProviderID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = instanceID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeAuthProvider200JSONResponse(payload(res)), nil
}

// AdminSearchAuthProviders reads one page of login method instances.
func (h *Handler) AdminSearchAuthProviders(ctx context.Context, req gen.AdminSearchAuthProvidersRequestObject) (gen.AdminSearchAuthProvidersResponseObject, error) {
	var in authprovider.SearchInput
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
	out := gen.AuthProviderPage{Items: make([]gen.AuthProvider, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchAuthProviders200JSONResponse(out), nil
}

// GetAuthProviderTypes lists the entity extensions of the login method kinds.
func (h *Handler) GetAuthProviderTypes(ctx context.Context, _ gen.GetAuthProviderTypesRequestObject) (gen.GetAuthProviderTypesResponseObject, error) {
	types, err := h.ops.Types(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.AuthProviderTypes{Items: make([]gen.AuthProviderType, 0, len(types))}
	for _, t := range types {
		out.Items = append(out.Items, typeResponse(t))
	}
	return gen.GetAuthProviderTypes200JSONResponse(out), nil
}

// AdminEnableAuthProviderType turns a kind on.
func (h *Handler) AdminEnableAuthProviderType(ctx context.Context, req gen.AdminEnableAuthProviderTypeRequestObject) (gen.AdminEnableAuthProviderTypeResponseObject, error) {
	name, err := entityext.ParseName(req.Name)
	if err != nil {
		return nil, err
	}
	d, err := h.ops.EnableType(ctx, name)
	if err != nil {
		return nil, err
	}
	return gen.AdminEnableAuthProviderType200JSONResponse(typeResponse(d)), nil
}

// AdminDisableAuthProviderType turns a kind off.
func (h *Handler) AdminDisableAuthProviderType(ctx context.Context, req gen.AdminDisableAuthProviderTypeRequestObject) (gen.AdminDisableAuthProviderTypeResponseObject, error) {
	name, err := entityext.ParseName(req.Name)
	if err != nil {
		return nil, err
	}
	d, err := h.ops.DisableType(ctx, name)
	if err != nil {
		return nil, err
	}
	return gen.AdminDisableAuthProviderType200JSONResponse(typeResponse(d)), nil
}

// TestAuthProvider tests the connection of an instance.
func (h *Handler) TestAuthProvider(ctx context.Context, req gen.TestAuthProviderRequestObject) (gen.TestAuthProviderResponseObject, error) {
	if err := h.tester.TestAuthProvider(ctx, instanceID(req.AuthProviderId)); err != nil {
		return nil, err
	}
	return gen.TestAuthProvider200JSONResponse{Id: req.AuthProviderId}, nil
}

func instanceID(id openapi_types.UUID) entity.AuthProviderID {
	return entity.NewID[entity.AuthProviderKind](id)
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// optionalID converts an optional UUID of a body to a typed id; nil stays nil.
func optionalID[K entity.Kind](op errcode.Operation, field string, id *openapi_types.UUID) (*entity.ID[K], error) {
	if id == nil {
		return nil, nil
	}
	if *id == uuid.Nil {
		return nil, authproviderapi.InvalidInput(op, field+" is not a UUID")
	}
	v := entity.NewID[K](*id)
	return &v, nil
}

// patchID converts a UUID text of an update to a typed id; null stays null.
func patchID[K entity.Kind](field string, v patch.Value[string]) (patch.Value[entity.ID[K]], error) {
	s, ok := v.Get()
	if !ok {
		if v.IsNull() {
			return patch.Null[entity.ID[K]](), nil
		}
		return patch.Omit[entity.ID[K]](), nil
	}
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		return patch.Value[entity.ID[K]]{}, authproviderapi.InvalidInput(errcode.Update, field+" is not a UUID")
	}
	return patch.Set(entity.NewID[K](id)), nil
}

// jsonOf converts a JSON value of a body to its bytes.
func jsonOf(op errcode.Operation, field string, v gen.JSON) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, authproviderapi.InvalidInput(op, field+" is not valid JSON")
	}
	return raw, nil
}

func groupProjects(list []gen.AuthProviderGroupProject) []authprovider.GroupProject {
	out := make([]authprovider.GroupProject, len(list))
	for i, p := range list {
		out[i] = authprovider.GroupProject{Group: p.Group, ProjectID: entity.NewID[entity.ProjectKind](p.ProjectId)}
	}
	return out
}

// updateInput converts an update body: a field left out is omitted.
func updateInput(b gen.UpdateAuthProviderInput) (authprovider.UpdateInput, error) {
	in := authprovider.UpdateInput{
		Name: b.Name, Rank: b.Rank, Enabled: b.Enabled, RequireApproval: b.RequireApproval,
		RequireSecondFactor: b.RequireSecondFactor, TrustEmail: b.TrustEmail,
		AllowedACRs: b.AllowedAcrs, EmailDomains: b.EmailDomains,
		CreateRole: b.CreateRole, GroupClaim: b.GroupClaim,
	}
	if b.Provisioning != nil {
		p := string(*b.Provisioning)
		in.Provisioning = &p
	}
	if b.RoleCap != nil {
		r := string(*b.RoleCap)
		in.RoleCap = &r
	}
	var err error
	if in.CreateDomainID, err = patchID[entity.DomainKind]("create_domain_id", b.CreateDomainId); err != nil {
		return in, err
	}
	if in.CreateResourcePolicyID, err = patchID[entity.ResourcePolicyKind]("create_resource_policy_id", b.CreateResourcePolicyId); err != nil {
		return in, err
	}
	if b.GroupProjects != nil {
		list := groupProjects(*b.GroupProjects)
		in.GroupProjects = &list
	}
	if b.Settings != nil {
		if in.Settings, err = jsonOf(errcode.Update, "settings", *b.Settings); err != nil {
			return in, err
		}
	}
	if b.Secret != nil {
		if in.Secret, err = jsonOf(errcode.Update, "secret", *b.Secret); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(v authprovider.Instance) gen.AuthProvider {
	out := gen.AuthProvider{
		Id:                   v.ID.UUID(),
		Slug:                 v.Slug,
		Kind:                 v.Kind,
		Name:                 v.Name,
		Rank:                 v.Rank,
		Enabled:              v.Enabled,
		Provisioning:         gen.AuthProvisioning(v.Provisioning),
		RequireApproval:      v.RequireApproval,
		RoleCap:              gen.AuthProviderRole(v.RoleCap),
		RequireSecondFactor:  v.RequireSecondFactor,
		AllowedAcrs:          nonNil(v.AllowedACRs),
		TrustEmail:           v.TrustEmail,
		EmailDomains:         nonNil(v.EmailDomains),
		GroupClaim:           v.GroupClaim,
		GroupProjects:        make([]gen.AuthProviderGroupProject, 0, len(v.GroupProjects)),
		Settings:             v.Settings.JSON(),
		SecretFields:         nonNil(v.SecretFields),
		CallbackUrl:          addressOf(v.Addresses.Callback),
		BackchannelLogoutUrl: addressOf(v.Addresses.BackchannelLogout),
		CreatedAt:            v.CreatedAt,
		UpdatedAt:            v.UpdatedAt,
	}
	if v.CreateDomainID != nil {
		id := v.CreateDomainID.UUID()
		out.CreateDomainId = &id
	}
	if v.CreateResourcePolicyID != nil {
		id := v.CreateResourcePolicyID.UUID()
		out.CreateResourcePolicyId = &id
	}
	if v.CreateRole != nil {
		role := gen.AuthProviderRole(*v.CreateRole)
		out.CreateRole = &role
	}
	for _, p := range v.GroupProjects {
		out.GroupProjects = append(out.GroupProjects, gen.AuthProviderGroupProject{Group: p.Group, ProjectId: p.ProjectID.UUID()})
	}
	return out
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// addressOf is nil for an address the instance has none of.
func addressOf(a string) *string {
	if a == "" {
		return nil
	}
	return &a
}

func typeResponse(d entityext.Description) gen.AuthProviderType {
	out := gen.AuthProviderType{
		Name:           string(d.Name),
		Enabled:        d.Enabled,
		SettingsSchema: d.SettingsSchema,
		SecretFields:   d.SecretFields,
		SecretSchema:   d.SecretSchema,
	}
	if out.SecretFields == nil {
		out.SecretFields = []string{}
	}
	if d.SecretSchema == nil {
		out.SecretSchema = json.RawMessage(`{}`)
	}
	return out
}

func payload(res query.Partial[entity.AuthProviderID, authprovider.Instance]) gen.PartialBulkAuthProviderPayload {
	out := gen.PartialBulkAuthProviderPayload{
		Successes: make([]gen.AuthProvider, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: authproviderapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.AuthProviderOrderBy) ([]query.Order[authprovider.OrderField], error) {
	out := make([]query.Order[authprovider.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field authprovider.OrderField
			dir   *gen.OrderDirection
		}{
			{authprovider.OrderCreatedAt, k.CreatedAt}, {authprovider.OrderUpdatedAt, k.UpdatedAt},
			{authprovider.OrderName, k.Name}, {authprovider.OrderRank, k.Rank},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(authproviderapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[authprovider.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
