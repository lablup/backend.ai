package appconfigfragmentsrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/appconfigfragments/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops appconfigapi.FragmentOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops appconfigapi.FragmentOps, v *validate.Validator) {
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

// AdminCreateAppConfigFragment creates a public fragment.
func (h *Handler) AdminCreateAppConfigFragment(ctx context.Context, req gen.AdminCreateAppConfigFragmentRequestObject) (gen.AdminCreateAppConfigFragmentResponseObject, error) {
	b := req.Body
	raw, err := appconfigapi.Raw(b.Settings, errcode.Create)
	if err != nil {
		return nil, err
	}
	in := appconfigapi.FragmentCreateInput(b.DefinitionId, b.Name, nil, raw)
	f, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateAppConfigFragment201JSONResponse(response(f)), nil
}

// CreateAppConfigFragment creates a fragment in a domain or a user.
func (h *Handler) CreateAppConfigFragment(ctx context.Context, req gen.CreateAppConfigFragmentRequestObject) (gen.CreateAppConfigFragmentResponseObject, error) {
	b := req.Body
	scope := appconfigapi.FragmentScopeFromAPI(b.Scope.DomainId, b.Scope.UserId)
	raw, err := appconfigapi.Raw(b.Settings, errcode.Create)
	if err != nil {
		return nil, err
	}
	in := appconfigapi.FragmentCreateInput(b.DefinitionId, b.Name, &scope, raw)
	f, err := h.ops.CreateScoped(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateAppConfigFragment201JSONResponse(response(f)), nil
}

// GetAppConfigFragment reads one fragment.
func (h *Handler) GetAppConfigFragment(ctx context.Context, req gen.GetAppConfigFragmentRequestObject) (gen.GetAppConfigFragmentResponseObject, error) {
	f, err := h.ops.Get(ctx, fragmentID(req.AppConfigFragmentId))
	if err != nil {
		return nil, err
	}
	return gen.GetAppConfigFragment200JSONResponse(response(f)), nil
}

// UpdateAppConfigFragment changes the settings of a fragment.
func (h *Handler) UpdateAppConfigFragment(ctx context.Context, req gen.UpdateAppConfigFragmentRequestObject) (gen.UpdateAppConfigFragmentResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	f, err := h.ops.Update(ctx, fragmentID(req.AppConfigFragmentId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateAppConfigFragment200JSONResponse(response(f)), nil
}

// PartialBulkUpdateAppConfigFragment updates each fragment.
func (h *Handler) PartialBulkUpdateAppConfigFragment(ctx context.Context, req gen.PartialBulkUpdateAppConfigFragmentRequestObject) (gen.PartialBulkUpdateAppConfigFragmentResponseObject, error) {
	items := make([]appconfig.FragmentUpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = appconfig.FragmentUpdateItem{ID: fragmentID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateAppConfigFragment200JSONResponse(payload(res)), nil
}

// PurgeAppConfigFragment deletes a fragment.
func (h *Handler) PurgeAppConfigFragment(ctx context.Context, req gen.PurgeAppConfigFragmentRequestObject) (gen.PurgeAppConfigFragmentResponseObject, error) {
	f, err := h.ops.Purge(ctx, fragmentID(req.AppConfigFragmentId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeAppConfigFragment200JSONResponse(response(f)), nil
}

// PartialBulkPurgeAppConfigFragment deletes each fragment of the ids.
func (h *Handler) PartialBulkPurgeAppConfigFragment(ctx context.Context, req gen.PartialBulkPurgeAppConfigFragmentRequestObject) (gen.PartialBulkPurgeAppConfigFragmentResponseObject, error) {
	ids := make([]entity.AppConfigFragmentID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = fragmentID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeAppConfigFragment200JSONResponse(payload(res)), nil
}

// AdminSearchAppConfigFragments reads one page of fragments.
func (h *Handler) AdminSearchAppConfigFragments(ctx context.Context, req gen.AdminSearchAppConfigFragmentsRequestObject) (gen.AdminSearchAppConfigFragmentsResponseObject, error) {
	var in appconfig.FragmentSearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy, func() (appconfig.FragmentFilter, error) {
			if b.Filter == nil {
				return appconfig.FragmentFilter{}, nil
			}
			return adminFilter(*b.Filter)
		}); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchAppConfigFragments200JSONResponse(page(res)), nil
}

// ScopedSearchAppConfigFragments reads one page of the fragments of a domain or a user.
func (h *Handler) ScopedSearchAppConfigFragments(ctx context.Context, req gen.ScopedSearchAppConfigFragmentsRequestObject) (gen.ScopedSearchAppConfigFragmentsResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, func() (appconfig.FragmentFilter, error) {
		if b.Filter == nil {
			return appconfig.FragmentFilter{}, nil
		}
		return scopedFilter(*b.Filter)
	})
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearch(ctx, appconfig.FragmentScopedSearchInput{
		Scope:               appconfigapi.FragmentScopeFromAPI(b.Scope.DomainId, b.Scope.UserId),
		FragmentSearchInput: in,
	})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchAppConfigFragments200JSONResponse(page(res)), nil
}

func searchInput(limit, offset *int, order *[]gen.AppConfigFragmentOrderBy, filter func() (appconfig.FragmentFilter, error)) (appconfig.FragmentSearchInput, error) {
	var in appconfig.FragmentSearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: limit, Offset: offset}).Page(); err != nil {
		return in, err
	}
	if in.Filter, err = filter(); err != nil {
		return in, err
	}
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func fragmentID(id openapi_types.UUID) entity.AppConfigFragmentID {
	return entity.NewID[entity.AppConfigFragmentKind](id)
}

func updateInput(b gen.UpdateAppConfigFragmentInput) (appconfig.FragmentUpdateInput, error) {
	in := appconfig.FragmentUpdateInput{}
	var err error
	if b.Settings != nil {
		if in.Settings, err = appconfigapi.Raw(*b.Settings, errcode.Update); err != nil {
			return in, err
		}
	}
	if b.Set != nil {
		if in.Set, err = appconfigapi.Raw(*b.Set, errcode.Update); err != nil {
			return in, err
		}
	}
	if b.Unset != nil {
		in.Unset = *b.Unset
	}
	return in, nil
}

func response(f appconfig.Fragment) gen.AppConfigFragment {
	return gen.AppConfigFragment{
		Id: f.ID.UUID(), DefinitionId: f.DefinitionID.UUID(), Name: f.Name,
		ScopeType: gen.AppConfigScopeType(f.ScopeType), ScopeId: f.ScopeID,
		Settings: rawJSON(f.Settings), CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}

func page(res query.Result[appconfig.Fragment]) gen.AppConfigFragmentPage {
	out := gen.AppConfigFragmentPage{Items: make([]gen.AppConfigFragment, 0, len(res.Items)), TotalCount: res.Total}
	for _, f := range res.Items {
		out.Items = append(out.Items, response(f))
	}
	return out
}

func payload(res query.Partial[entity.AppConfigFragmentID, appconfig.Fragment]) gen.PartialBulkAppConfigFragmentPayload {
	out := gen.PartialBulkAppConfigFragmentPayload{
		Successes: make([]gen.AppConfigFragment, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, f := range res.Successes {
		out.Successes = append(out.Successes, response(f))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: appconfigapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.AppConfigFragmentOrderBy) ([]query.Order[appconfig.FragmentOrderField], error) {
	out := make([]query.Order[appconfig.FragmentOrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(invalid, *k.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[appconfig.FragmentOrderField]{Field: appconfig.FragmentOrderCreatedAt, Direction: d})
	}
	return out, nil
}

// filterParts are the conditions the admin and the scoped filter share; the two generated
// types differ only in the name.
type filterParts struct {
	id, definitionID, scopeID *gen.UUIDFilter
	scopeType                 *gen.AppConfigScopeTypeEnumFilter
	createdAt, updatedAt      *gen.DateTimeFilter
	labels                    *gen.EntityLabelRelationFilter
	definition                *gen.AppConfigDefinitionRelationFilter
}

func adminFilter(f gen.AdminAppConfigFragmentFilter) (appconfig.FragmentFilter, error) {
	out, err := filterOf(filterParts{f.Id, f.DefinitionId, f.ScopeId, f.ScopeType, f.CreatedAt, f.UpdatedAt, f.Labels, f.Definition})
	if err != nil {
		return out, err
	}
	if out.And, err = nestedAdmin(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedAdmin(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nestedAdmin(f.NOT)
	return out, err
}

func scopedFilter(f gen.ScopedAppConfigFragmentFilter) (appconfig.FragmentFilter, error) {
	out, err := filterOf(filterParts{f.Id, f.DefinitionId, f.ScopeId, f.ScopeType, f.CreatedAt, f.UpdatedAt, f.Labels, f.Definition})
	if err != nil {
		return out, err
	}
	if out.And, err = nestedScoped(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedScoped(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nestedScoped(f.NOT)
	return out, err
}

func nestedAdmin(list *[]gen.AdminAppConfigFragmentFilter) ([]appconfig.FragmentFilter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]appconfig.FragmentFilter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func nestedScoped(list *[]gen.ScopedAppConfigFragmentFilter) ([]appconfig.FragmentFilter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]appconfig.FragmentFilter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func filterOf(p filterParts) (appconfig.FragmentFilter, error) {
	out := appconfig.FragmentFilter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(p.id)), DefinitionID: restfilter.UUID((*restfilter.UUIDInput)(p.definitionID)), ScopeID: restfilter.UUID((*restfilter.UUIDInput)(p.scopeID)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(p.createdAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(p.updatedAt)),
		Labels: labels(p.labels),
	}
	if d := p.definition; d != nil {
		out.Definition = definitionRelation(d)
	}
	var err error
	if out.ScopeType, err = restfilter.EnumFilter[gen.AppConfigScopeType, appconfig.ScopeType](invalid, (*restfilter.EnumInput[gen.AppConfigScopeType])(p.scopeType)); err != nil {
		return out, err
	}
	return out, nil
}

// rawJSON decodes the settings of a row into the value the response encodes.
func rawJSON(b []byte) gen.JSON { return json.RawMessage(b) }

func invalid(msg string) error { return appconfigapi.InvalidFilter(appconfig.FragmentType(), msg) }

// definitionRelation converts the filter on the definition of a fragment.
func definitionRelation(f *gen.AppConfigDefinitionRelationFilter) *query.Relation[appconfig.DefinitionFilter] {
	one := func(d *gen.AppConfigDefinitionFilter) *appconfig.DefinitionFilter {
		if d == nil {
			return nil
		}
		return &appconfig.DefinitionFilter{
			EntityID: restfilter.UUID((*restfilter.UUIDInput)(d.Id)), Name: restfilter.String((*restfilter.StringInput)(d.Name)),
			CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(d.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(d.UpdatedAt)),
		}
	}
	return &query.Relation[appconfig.DefinitionFilter]{Some: one(f.Some), Every: one(f.Every), None: one(f.None), Exists: f.Exists}
}
