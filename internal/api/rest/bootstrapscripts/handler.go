package bootstrapscriptsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/bootstrapscriptapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/bootstrapscripts/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops bootstrapscriptapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops bootstrapscriptapi.Ops, v *validate.Validator) {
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

func scriptID(id openapi_types.UUID) entity.BootstrapScriptID {
	return entity.NewFieldID[entity.BootstrapScriptKind](id)
}

// CreateBootstrapScript creates a script of a user with its first revision.
func (h *Handler) CreateBootstrapScript(ctx context.Context, req gen.CreateBootstrapScriptRequestObject) (gen.CreateBootstrapScriptResponseObject, error) {
	b := req.Body
	s, err := h.ops.Create(ctx, bootstrapscript.CreateInput{UserID: entity.NewID[entity.UserKind](b.UserId), Script: b.Script})
	if err != nil {
		return nil, err
	}
	return gen.CreateBootstrapScript201JSONResponse(response(s)), nil
}

// GetBootstrapScript reads a script.
func (h *Handler) GetBootstrapScript(ctx context.Context, req gen.GetBootstrapScriptRequestObject) (gen.GetBootstrapScriptResponseObject, error) {
	s, err := h.ops.Get(ctx, scriptID(req.BootstrapScriptId))
	if err != nil {
		return nil, err
	}
	return gen.GetBootstrapScript200JSONResponse(response(s)), nil
}

// AddBootstrapScriptRevision adds a revision to a script.
func (h *Handler) AddBootstrapScriptRevision(ctx context.Context, req gen.AddBootstrapScriptRevisionRequestObject) (gen.AddBootstrapScriptRevisionResponseObject, error) {
	v, err := h.ops.AddRevision(ctx, scriptID(req.BootstrapScriptId), bootstrapscript.RevisionInput{Script: req.Body.Script})
	if err != nil {
		return nil, err
	}
	return gen.AddBootstrapScriptRevision201JSONResponse(revisionResponse(v)), nil
}

// SwitchDefaultBootstrapScript makes a script the default of its user.
func (h *Handler) SwitchDefaultBootstrapScript(ctx context.Context, req gen.SwitchDefaultBootstrapScriptRequestObject) (gen.SwitchDefaultBootstrapScriptResponseObject, error) {
	s, err := h.ops.SwitchDefault(ctx, scriptID(req.BootstrapScriptId))
	if err != nil {
		return nil, err
	}
	return gen.SwitchDefaultBootstrapScript200JSONResponse(response(s)), nil
}

// UnsetDefaultBootstrapScript removes the default of the user if the script is the default.
func (h *Handler) UnsetDefaultBootstrapScript(ctx context.Context, req gen.UnsetDefaultBootstrapScriptRequestObject) (gen.UnsetDefaultBootstrapScriptResponseObject, error) {
	s, err := h.ops.UnsetDefault(ctx, scriptID(req.BootstrapScriptId))
	if err != nil {
		return nil, err
	}
	return gen.UnsetDefaultBootstrapScript200JSONResponse(response(s)), nil
}

// PurgeBootstrapScript deletes a script with its revisions.
func (h *Handler) PurgeBootstrapScript(ctx context.Context, req gen.PurgeBootstrapScriptRequestObject) (gen.PurgeBootstrapScriptResponseObject, error) {
	s, err := h.ops.Purge(ctx, scriptID(req.BootstrapScriptId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeBootstrapScript200JSONResponse(response(s)), nil
}

// ScopedSearchBootstrapScripts reads one page of the scripts of users.
func (h *Handler) ScopedSearchBootstrapScripts(ctx context.Context, req gen.ScopedSearchBootstrapScriptsRequestObject) (gen.ScopedSearchBootstrapScriptsResponseObject, error) {
	b := req.Body
	ids := make([]entity.UserID, len(b.Scope.UserIds))
	for i, id := range b.Scope.UserIds {
		ids[i] = entity.NewID[entity.UserKind](id)
	}
	users, err := bootstrapscriptapi.Users(ids)
	if err != nil {
		return nil, err
	}
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearch(ctx, users, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchBootstrapScripts200JSONResponse(page(res)), nil
}

// MySearchBootstrapScripts reads one page of the scripts of the acting user.
func (h *Handler) MySearchBootstrapScripts(ctx context.Context, req gen.MySearchBootstrapScriptsRequestObject) (gen.MySearchBootstrapScriptsResponseObject, error) {
	users, err := bootstrapscriptapi.MyUsers(ctx)
	if err != nil {
		return nil, err
	}
	var in bootstrapscript.SearchInput
	if b := req.Body; b != nil {
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, users, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchBootstrapScripts200JSONResponse(page(res)), nil
}

// SearchBootstrapScriptRevisionsOfBootstrapScript reads one page of the revisions of a script.
func (h *Handler) SearchBootstrapScriptRevisionsOfBootstrapScript(ctx context.Context, req gen.SearchBootstrapScriptRevisionsOfBootstrapScriptRequestObject) (gen.SearchBootstrapScriptRevisionsOfBootstrapScriptResponseObject, error) {
	var in bootstrapscript.RevisionSearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if f := b.Filter; f != nil {
			in.Filter = bootstrapscript.RevisionFilter{
				RevisionNumber: restfilter.Int((*restfilter.IntInput)(f.RevisionNumber)),
				CreatedAt:      restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = revisionOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.SearchRevisions(ctx, scriptID(req.BootstrapScriptId), in)
	if err != nil {
		return nil, err
	}
	out := gen.BootstrapScriptRevisionPage{Items: make([]gen.BootstrapScriptRevision, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, revisionResponse(v))
	}
	return gen.SearchBootstrapScriptRevisionsOfBootstrapScript200JSONResponse(out), nil
}

func searchInput(limit, offset *int, order *[]gen.BootstrapScriptOrderBy, filter *gen.ScopedBootstrapScriptFilter) (bootstrapscript.SearchInput, error) {
	var in bootstrapscript.SearchInput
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
		for _, k := range *order {
			if k.CreatedAt == nil {
				continue
			}
			dir, err := restfilter.Direction(bootstrapscriptapi.InvalidFilter, *k.CreatedAt)
			if err != nil {
				return in, err
			}
			in.Order = append(in.Order, query.Order[bootstrapscript.OrderField]{Field: bootstrapscript.OrderCreatedAt, Direction: dir})
		}
	}
	return in, nil
}

func scopedFilter(f gen.ScopedBootstrapScriptFilter) (bootstrapscript.Filter, error) {
	out := bootstrapscript.Filter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), IsDefault: f.IsDefault,
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
	nest := func(list *[]gen.ScopedBootstrapScriptFilter) ([]bootstrapscript.Filter, error) {
		if list == nil || len(*list) == 0 {
			return nil, nil
		}
		res := make([]bootstrapscript.Filter, len(*list))
		for i, c := range *list {
			var err error
			if res[i], err = scopedFilter(c); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	var err error
	if out.And, err = nest(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nest(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nest(f.NOT)
	return out, err
}

func revisionOrders(keys []gen.BootstrapScriptRevisionOrderBy) ([]query.Order[bootstrapscript.RevisionOrderField], error) {
	out := make([]query.Order[bootstrapscript.RevisionOrderField], 0, len(keys))
	for _, k := range keys {
		for _, a := range []struct {
			d *gen.OrderDirection
			f bootstrapscript.RevisionOrderField
		}{{k.RevisionNumber, bootstrapscript.OrderRevisionNumber}, {k.CreatedAt, bootstrapscript.OrderRevisionCreatedAt}} {
			if a.d == nil {
				continue
			}
			dir, err := restfilter.Direction(bootstrapscriptapi.InvalidFilter, *a.d)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[bootstrapscript.RevisionOrderField]{Field: a.f, Direction: dir})
		}
	}
	return out, nil
}

func response(s bootstrapscript.Script) gen.BootstrapScript {
	return gen.BootstrapScript{
		Id: s.ID.UUID(), UserId: s.UserID.UUID(), IsDefault: s.IsDefault, CreatedAt: s.CreatedAt,
		LatestRevisionId: s.LatestRevisionID.UUID(),
	}
}

func revisionResponse(v bootstrapscript.Revision) gen.BootstrapScriptRevision {
	out := gen.BootstrapScriptRevision{
		Id: v.ID.UUID(), BootstrapScriptId: v.ScriptID.UUID(), RevisionNumber: int(v.RevisionNumber),
		Script: v.Script, CreatedAt: v.CreatedAt,
	}
	if v.CreatorID != nil {
		id := v.CreatorID.UUID()
		out.CreatorId = &id
	}
	return out
}

func page(res query.Result[bootstrapscript.Script]) gen.BootstrapScriptPage {
	out := gen.BootstrapScriptPage{Items: make([]gen.BootstrapScript, 0, len(res.Items)), TotalCount: res.Total}
	for _, s := range res.Items {
		out.Items = append(out.Items, response(s))
	}
	return out
}
