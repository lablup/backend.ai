package ingressstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingress/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches all ingresses. It needs the global READ.
func (s *Store) GlobalSearch(ctx context.Context, in ingress.SearchInput) (query.Result[ingress.Ingress], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// SearchOfGroup searches the ingresses of an ingress group. It needs the global READ of
// ingresses, not a permission on the group. A group that does not exist has an empty page.
func (s *Store) SearchOfGroup(ctx context.Context, id ingressgroupid.IngressGroupID, in ingress.SearchInput) (query.Result[ingress.Ingress], error) {
	return pipeline.Read(ctx, s.std.Pipeline, parentRead{s: s, parent: search.Eq(schema.IngressesIngressGroupID, id), in: in})
}

// SearchOfExecutionEnvironment searches the ingresses of an execution environment. It needs the
// global READ of ingresses, not a permission on the environment. An environment that does not
// exist has an empty page.
func (s *Store) SearchOfExecutionEnvironment(ctx context.Context, id entity.ExecutionEnvironmentID, in ingress.SearchInput) (query.Result[ingress.Ingress], error) {
	return pipeline.Read(ctx, s.std.Pipeline, parentRead{s: s, parent: search.Eq(schema.IngressesExecutionEnvironmentID, id), in: in})
}

// ListUnderGroup reads the ingresses of an ingress group, the list field under it. An acting
// user without the global READ of ingresses has an empty page, not an error.
func (s *Store) ListUnderGroup(ctx context.Context, id ingressgroupid.IngressGroupID, in ingress.SearchInput) (query.Result[ingress.Ingress], error) {
	return s.listUnder(ctx, parentRead{s: s, parent: search.Eq(schema.IngressesIngressGroupID, id), in: in})
}

// ListUnderExecutionEnvironment is ListUnderGroup for an execution environment.
func (s *Store) ListUnderExecutionEnvironment(ctx context.Context, id entity.ExecutionEnvironmentID, in ingress.SearchInput) (query.Result[ingress.Ingress], error) {
	return s.listUnder(ctx, parentRead{s: s, parent: search.Eq(schema.IngressesExecutionEnvironmentID, id), in: in})
}

// listUnder asks the READ of ingresses in the global scope, not in the parent: an ingress is in
// no other scope. A project that uses a group reaches the group, and a role of the project with
// the READ of ingresses would else list ingresses it cannot get.
func (s *Store) listUnder(ctx context.Context, r parentRead) (query.Result[ingress.Ingress], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: ingress.ListUnderOperation(), Parents: []entity.RuntimeID{s.global}}, r)
}

// parentRead is the search of the ingresses that hold the condition of one parent.
type parentRead struct {
	s      *Store
	parent search.Cond
	in     ingress.SearchInput
}

func (r parentRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: ingress.SearchOperation()}
}

func (parentRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r parentRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingress.Ingress], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[ingress.Ingress]{}, err
	}
	q.Where = search.And(q.Where, r.parent)
	res, err := r.s.searcher.Global(ctx, tx, q)
	if err != nil || len(res.Items) == 0 {
		return res, err
	}
	return res, r.s.rows.Fill(ctx, tx, res.Items)
}

func (ingressRows) SearchOp() rbac.GlobalOp { return ingress.SearchOperation() }

func (r ingressRows) Searcher() *search.Searcher[ingress.Ingress] { return r.s.searcher }

func (r ingressRows) SearchQuery(in ingress.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{
		Where: r.s.filters.Cond(in.Filter), Order: order, Page: in.Page, Skip: in.Skip,
		Columns: []schema.AnyCol{
			schema.IngressesID, schema.IngressesIngressGroupID, schema.IngressesExecutionEnvironmentID,
			schema.IngressesKind, schema.IngressesSettings, schema.IngressesGatewayNamespace,
			schema.IngressesGatewayName, schema.IngressesCreatedAt, schema.IngressesUpdatedAt,
		},
	}, nil
}

// Fill reads the settings of the Gateways of one page in one statement.
func (r ingressRows) Fill(ctx context.Context, tx pgx.Tx, items []ingress.Ingress) error {
	ids := make([]uuid.UUID, len(items))
	for i, v := range items {
		ids[i] = v.ID.UUID()
	}
	auths, err := r.s.auths(ctx, tx, ids, errcode.Search)
	if err != nil {
		return err
	}
	for i := range items {
		if auth, ok := auths[items[i].ID]; ok {
			items[i].Auth = &auth
		}
	}
	return nil
}

// ingressScanner reads the columns of SearchQuery.
type ingressScanner struct{}

func (ingressScanner) Scan(r search.Row) (ingress.Ingress, error) {
	var v sqlgen.Ingress
	err := r.Scan(&v.ID, &v.IngressGroupID, &v.ExecutionEnvironmentID, &v.Kind, &v.Settings,
		&v.GatewayNamespace, &v.GatewayName, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return ingress.Ingress{}, err
	}
	return toIngress(v), nil
}
