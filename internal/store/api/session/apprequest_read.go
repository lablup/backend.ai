package sessionstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ListAppRequests searches the requests to start and stop the apps of a session. The caller
// needs the READ of the session; a session the caller may not read has an empty page. A read
// records no audit entry.
func (s *Store) ListAppRequests(ctx context.Context, id entity.SessionID, in session.AppRequestSearchInput) (query.Result[session.AppRequest], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: session.ListAppRequestsOperation(), Parents: []entity.RuntimeID{id.Runtime()}}, appRequestList{s: s, in: in})
}

// appRequestList is the read of ListAppRequests.
type appRequestList struct {
	s  *Store
	in session.AppRequestSearchInput
}

func (appRequestList) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r appRequestList) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[session.AppRequest], error) {
	order, err := search.Resolve(r.s.appRequestSpec, r.s.appRequestOrders, r.in.Order)
	if err != nil {
		return query.Result[session.AppRequest]{}, err
	}
	out, err := r.s.appRequestSearcher.Scoped(ctx, tx, g.Scopes, search.Query{
		Where: appRequestCond(r.in.Filter), Order: order, Page: r.in.Page, Columns: appRequestColumns(), Skip: r.in.Skip,
	})
	if err != nil {
		return out, err
	}
	return out, r.s.setAppIngresses(ctx, tx, out.Items)
}

// appRequestCond turns a filter into a condition.
func appRequestCond(f session.AppRequestFilter) search.Cond {
	var cs []search.Cond
	if f.Status != nil {
		cs = append(cs, enumCond(schema.SessionAppRequestsStatus, f.Status, false))
	}
	if f.AppName != nil {
		cs = append(cs, search.Match(schema.SessionAppRequestsAppName, *f.AppName))
	}
	if f.Operation != nil {
		cs = append(cs, enumCond(schema.SessionAppRequestsOperation, f.Operation, false))
	}
	return search.And(cs...)
}

// appRequestColumns are the columns appRequestScanner reads, in order.
func appRequestColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.SessionAppRequestsID, schema.SessionAppRequestsSessionID, schema.SessionAppRequestsKernelID,
		schema.SessionAppRequestsAppName, schema.SessionAppRequestsOperation, schema.SessionAppRequestsArguments,
		schema.SessionAppRequestsEnviron, schema.SessionAppRequestsStatus, schema.SessionAppRequestsErrorMessage,
		schema.SessionAppRequestsCreatedAt, schema.SessionAppRequestsUpdatedAt,
	}
}

// appRequestScanner reads a row of session_app_requests.
type appRequestScanner struct{}

func (appRequestScanner) Scan(row search.Row) (session.AppRequest, error) {
	var v sqlgen.SessionAppRequest
	if err := row.Scan(&v.ID, &v.SessionID, &v.KernelID, &v.AppName, &v.Operation, &v.Arguments, &v.Environ,
		&v.Status, &v.ErrorMessage, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return session.AppRequest{}, err
	}
	return toAppRequest(v)
}

// GetAppRequest reads one request by id. The caller needs the READ of its session; a request
// that does not exist and one of a session the caller may not read answer the same.
func (s *Store) GetAppRequest(ctx context.Context, id session.AppRequestID) (session.AppRequest, error) {
	return pipeline.Read(ctx, s.std.Pipeline, &appRequestGet{s: s, id: id})
}

// appRequestGet is the read of GetAppRequest.
type appRequestGet struct {
	s   *Store
	id  session.AppRequestID
	got sqlgen.SessionAppRequest
}

func (*appRequestGet) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: session.GetAppRequestOperation()}
}

func (*appRequestGet) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *appRequestGet) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	got, err := r.s.q.GetSessionAppRequest(ctx, tx, r.id.UUID())
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	r.got = got
	return []entity.RuntimeID{got.SessionID.Runtime()}, nil
}

func (r *appRequestGet) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (session.AppRequest, error) {
	out, err := toAppRequest(r.got)
	if err != nil {
		return session.AppRequest{}, err
	}
	requests := []session.AppRequest{out}
	if err := r.s.setAppIngresses(ctx, tx, requests); err != nil {
		return session.AppRequest{}, err
	}
	return requests[0], nil
}
