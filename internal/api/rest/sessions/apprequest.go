package sessionsrest

import (
	"context"
	"slices"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// appRequestResponses converts requests, each with the id of the ingress of its app when the
// caller may read the ingress.
func (h *Handler) appRequestResponses(ctx context.Context, requests []session.AppRequest) ([]gen.SessionAppRequest, error) {
	var ids []ingress.IngressID
	for _, r := range requests {
		if r.IngressID != nil && !slices.Contains(ids, *r.IngressID) {
			ids = append(ids, *r.IngressID)
		}
	}
	var readable []ingress.IngressID
	if len(ids) > 0 {
		res, err := h.ingresses.BulkGetIngresses(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, v := range res.Successes {
			readable = append(readable, v.ID)
		}
	}
	out := make([]gen.SessionAppRequest, len(requests))
	for i, r := range requests {
		out[i] = appRequestResponse(r)
		if r.IngressID != nil && slices.Contains(readable, *r.IngressID) {
			out[i].IngressId = new(r.IngressID.UUID())
		}
	}
	return out, nil
}

// appRequestSearchInput converts the body of a search of the requests of apps.
func appRequestSearchInput(b *gen.SearchSessionAppRequestsOfSessionJSONRequestBody) (session.AppRequestSearchInput, error) {
	if b == nil {
		return session.AppRequestSearchInput{}, nil
	}
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return session.AppRequestSearchInput{}, err
	}
	in := session.AppRequestSearchInput{Page: page}
	if b.OrderBy != nil {
		in.Order = make([]query.Order[session.AppRequestOrderField], 0, len(*b.OrderBy))
		for _, k := range *b.OrderBy {
			if k.CreatedAt == nil {
				continue
			}
			d, err := restfilter.Direction(invalidSearch, *k.CreatedAt)
			if err != nil {
				return in, err
			}
			in.Order = append(in.Order, query.Order[session.AppRequestOrderField]{Field: session.AppRequestOrderCreatedAt, Direction: d})
		}
	}
	if f := b.Filter; f != nil {
		in.Filter.AppName = stringFilter(f.AppName)
		if s := f.Status; s != nil {
			if in.Filter.Status, err = enumFilter[gen.SessionAppRequestStatus, session.AppRequestStatus]((*restfilter.EnumInput[gen.SessionAppRequestStatus])(s)); err != nil {
				return in, err
			}
		}
		if o := f.Operation; o != nil {
			if in.Filter.Operation, err = enumFilter[gen.SessionAppOperation, session.AppOperation]((*restfilter.EnumInput[gen.SessionAppOperation])(o)); err != nil {
				return in, err
			}
		}
	}
	return in, nil
}
