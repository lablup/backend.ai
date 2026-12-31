package ingressfrontendstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// AdminSearchIngresses reads one page of all ingresses (a superadmin or a monitor). An ingress
// whose deletion is wanted is in it like another.
func (s *Store) AdminSearchIngresses(ctx context.Context, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error) {
	return pipeline.Read(ctx, s.env, adminIngressRead{s: s, in: in})
}

type adminIngressRead struct {
	s  *Store
	in ingressfrontend.IngressSearchInput
}

func (adminIngressRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: ingressfrontend.AdminSearchIngressesOperation()}
}

func (adminIngressRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r adminIngressRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressfrontend.Ingress], error) {
	return r.s.ingressPage(ctx, tx, r.in, search.Cond{})
}

// SearchIngressesOfProject reads one page of the ingresses a project owns, with the READ of the
// project. An ingress shared with the project is not one of them. An ingress the acting user may
// not read is in neither the page nor the total.
func (s *Store) SearchIngressesOfProject(ctx context.Context, project entity.ProjectID, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error) {
	return s.ingressesUnder(ctx, parentIngressRead{
		s: s, parent: ingressParent{id: project.Runtime()}, op: ingressfrontend.SearchIngressesOfProjectOperation(),
		where: ownedByProject(project), in: in,
	})
}

// SearchIngressesOfTarget reads one page of the ingresses of a session or a deployment, with the
// READ of it. An ingress the acting user may not read is in neither the page nor the total.
func (s *Store) SearchIngressesOfTarget(ctx context.Context, target entity.RuntimeID, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error) {
	return s.ingressesUnder(ctx, parentIngressRead{
		s: s, parent: ingressParent{id: target}, op: ingressfrontend.SearchIngressesOfTargetOperation(target.Type),
		where: ofTarget(target), in: in,
	})
}

// ingressesUnder reads the page of one parent, and the error of a refused parent.
func (s *Store) ingressesUnder(ctx context.Context, r pipeline.NestedReadableReader[ingressParent, query.Result[ingressfrontend.Ingress]]) (query.Result[ingressfrontend.Ingress], error) {
	res, err := pipeline.ReadNestedReadable(ctx, s.env, r)
	if err != nil {
		return query.Result[ingressfrontend.Ingress]{}, err
	}
	if len(res.Failed) > 0 {
		return query.Result[ingressfrontend.Ingress]{}, res.Failed[0].Err
	}
	return res.Successes[0], nil
}

// ingressParent is the project, the session or the deployment of a search as a pipeline.ID.
type ingressParent struct {
	id entity.RuntimeID
}

func (p ingressParent) Runtime() entity.RuntimeID { return p.id }

// parentIngressRead is the search of the ingresses under one parent that where matches.
type parentIngressRead struct {
	s      *Store
	parent ingressParent
	op     rbac.BulkOp
	where  search.Cond
	in     ingressfrontend.IngressSearchInput
}

func (r parentIngressRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: r.op}
}

func (parentIngressRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r parentIngressRead) Parents() []ingressParent { return []ingressParent{r.parent} }

// ReadableBy is the condition of the ingresses the user may read.
func (parentIngressRead) ReadableBy(user entity.UserID) search.Cond {
	return readableIngress(user)
}

func (r parentIngressRead) Read(ctx context.Context, tx pgx.Tx, _ []ingressParent, readable search.Cond) ([]query.Result[ingressfrontend.Ingress], error) {
	res, err := r.s.ingressPage(ctx, tx, r.in, search.And(r.where, readable))
	if err != nil {
		return nil, err
	}
	return []query.Result[ingressfrontend.Ingress]{res}, nil
}

func readableIngress(user entity.UserID) search.Cond {
	return search.ReadableEntity(schema.IngressesID, ingress.Kind{}.Type(), user)
}

func ownedByProject(project entity.ProjectID) search.Cond {
	return search.OwnedBy(schema.IngressesID, ingress.Kind{}.Type(), project.Runtime())
}

// ofTarget matches the ingresses whose backend sends the requests to target.
func ofTarget(target entity.RuntimeID) search.Cond {
	return search.And(
		search.Eq(schema.IngressesEntityType, string(target.Type)),
		search.Eq(schema.IngressesEntityID, target.UUID),
	)
}

// ingressPage reads one page of the ingresses under the filter and the condition of the parent,
// then reads each of them with its frontends.
func (s *Store) ingressPage(ctx context.Context, tx pgx.Tx, in ingressfrontend.IngressSearchInput, parent search.Cond) (query.Result[ingressfrontend.Ingress], error) {
	order, err := search.Resolve(s.ingressSpec, s.ingressOrders, in.Order)
	if err != nil {
		return query.Result[ingressfrontend.Ingress]{}, err
	}
	ids, err := s.ingressSearcher.Global(ctx, tx, search.Query{
		Where: search.And(s.ingressFilters.Cond(in.Filter), parent), Order: order, Page: in.Page, Skip: in.Skip,
		Columns: []schema.AnyCol{schema.IngressesID},
	})
	if err != nil {
		return query.Result[ingressfrontend.Ingress]{}, err
	}
	out := query.Result[ingressfrontend.Ingress]{Total: ids.Total, HasNext: ids.HasNext, HasPrevious: ids.HasPrevious}
	if len(ids.Items) == 0 {
		return out, nil
	}
	got, err := ingressRows{s: s}.ReadMany(ctx, tx, ids.Items, errcode.Search)
	if err != nil {
		return query.Result[ingressfrontend.Ingress]{}, err
	}
	out.Items = make([]ingressfrontend.Ingress, 0, len(ids.Items))
	for _, id := range ids.Items {
		if v, ok := got[id]; ok {
			out.Items = append(out.Items, v)
		}
	}
	return out, nil
}

// ingressIDScanner reads the id of an ingress. The rows are read by id afterwards.
type ingressIDScanner struct{}

func (ingressIDScanner) Scan(r search.Row) (ingress.IngressID, error) {
	var id ingress.IngressID
	err := r.Scan(&id)
	return id, err
}
