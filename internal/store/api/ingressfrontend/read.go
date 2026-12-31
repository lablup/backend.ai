package ingressfrontendstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/ingressfrontend/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GetFrontend reads one frontend with the READ of its ingress. It reads from the primary and
// records no audit entry.
func (s *Store) GetFrontend(ctx context.Context, id ingressfrontendid.FrontendID) (ingressfrontend.FrontendInfo, error) {
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id})
}

type getRead struct {
	s  *Store
	id ingressfrontendid.FrontendID
}

func (getRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.GetOperation()}
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return r.s.ingressOfFrontend(ctx, tx, r.id, errcode.Read)
}

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.FrontendInfo, error) {
	items, err := r.s.byID(ctx, tx, ingressfrontendid.Kind{}.FieldType(), []ingressfrontendid.FrontendID{r.id})
	if err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	if len(items) == 0 {
		return ingressfrontend.FrontendInfo{}, errcode.NewEntity(ingressfrontendid.Kind{}.FieldType(), errcode.Read, errcode.NotFound)
	}
	return items[0], nil
}

// SearchOfTarget reads one page of the frontends of a session or a deployment, with the READ of
// it. A frontend whose ingress the acting user may not read is in neither the page nor the total.
func (s *Store) SearchOfTarget(ctx context.Context, target entity.RuntimeID, in ingressfrontend.SearchInput) (query.Result[ingressfrontend.FrontendInfo], error) {
	return s.frontendsUnder(ctx, parentFrontendRead{
		s: s, parent: ingressParent{id: target}, op: ingressfrontend.SearchOfTargetOperation(target.Type), in: in,
		where: func(ctx context.Context, tx pgx.Tx) (search.Cond, error) {
			ingresses, err := s.q.ListIngressesOfTarget(ctx, tx, sqlgen.ListIngressesOfTargetParams{
				EntityType: string(target.Type), EntityID: target.UUID,
			})
			if err != nil {
				return search.Cond{}, db.TranslateError(err, target.Type, errcode.Search)
			}
			return search.In(schema.IngressFrontendsIngressID, ingresses), nil
		},
	})
}

// SearchOfGroup reads one page of the frontends of an ingress gateway group, with the READ of
// the group. A frontend whose ingress the acting user may not read is left out before the page
// is cut.
func (s *Store) SearchOfGroup(ctx context.Context, group ingressgatewaygroup.IngressGatewayGroupID, in ingressfrontend.SearchInput) (query.Result[ingressfrontend.FrontendInfo], error) {
	return s.frontendsUnder(ctx, parentFrontendRead{
		s: s, parent: ingressParent{id: group.Runtime()}, op: ingressfrontend.SearchOfGroupOperation(), in: in,
		where: func(context.Context, pgx.Tx) (search.Cond, error) {
			return search.Eq(schema.IngressFrontendsIngressGatewayGroupID, group), nil
		},
	})
}

// SearchOfProject reads one page of the frontends of the sessions and deployments of a project,
// with the READ of the project. A frontend whose ingress the acting user may not read is left out
// before the page is cut.
func (s *Store) SearchOfProject(ctx context.Context, project entity.ProjectID, in ingressfrontend.SearchInput) (query.Result[ingressfrontend.FrontendInfo], error) {
	return s.frontendsUnder(ctx, parentFrontendRead{
		s: s, parent: ingressParent{id: project.Runtime()}, op: ingressfrontend.SearchOfProjectOperation(), in: in,
		// The ingresses of the sessions and deployments whose row names the project.
		where: func(ctx context.Context, tx pgx.Tx) (search.Cond, error) {
			rows, err := s.q.ListIngressesOfProject(ctx, tx, project)
			if err != nil {
				return search.Cond{}, db.TranslateError(err, entity.ProjectKind{}.Type(), errcode.Search)
			}
			return search.In(schema.IngressFrontendsIngressID, ingressesOf(rows)), nil
		},
	})
}

// frontendsUnder reads the page of one parent, and the error of a refused parent.
func (s *Store) frontendsUnder(ctx context.Context, r parentFrontendRead) (query.Result[ingressfrontend.FrontendInfo], error) {
	res, err := pipeline.ReadNestedReadable(ctx, s.env, r)
	if err != nil {
		return query.Result[ingressfrontend.FrontendInfo]{}, err
	}
	if len(res.Failed) > 0 {
		return query.Result[ingressfrontend.FrontendInfo]{}, res.Failed[0].Err
	}
	return res.Successes[0], nil
}

// parentFrontendRead is the search of the frontends under one parent.
type parentFrontendRead struct {
	s      *Store
	parent ingressParent
	op     rbac.BulkOp
	// where reads the condition of the parent.
	where func(ctx context.Context, tx pgx.Tx) (search.Cond, error)
	in    ingressfrontend.SearchInput
}

func (r parentFrontendRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: r.op}
}

func (parentFrontendRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r parentFrontendRead) Parents() []ingressParent { return []ingressParent{r.parent} }

// ReadableBy is the condition of the frontends whose ingress the user may read.
func (parentFrontendRead) ReadableBy(user entity.UserID) search.Cond {
	return search.ReadableEntity(schema.IngressFrontendsIngressID, ingress.Kind{}.Type(), user)
}

func (r parentFrontendRead) Read(ctx context.Context, tx pgx.Tx, _ []ingressParent, readable search.Cond) ([]query.Result[ingressfrontend.FrontendInfo], error) {
	where, err := r.where(ctx, tx)
	if err != nil {
		return nil, err
	}
	res, err := r.s.page(ctx, tx, pageOf{owner: r.parent.id.Type, in: r.in, parent: search.And(where, readable)})
	if err != nil {
		return nil, err
	}
	return []query.Result[ingressfrontend.FrontendInfo]{res}, nil
}

func ingressesOf(rows []sqlgen.ListIngressesOfProjectRow) []ingress.IngressID {
	out := make([]ingress.IngressID, len(rows))
	for i, row := range rows {
		out[i] = row.IngressID
	}
	return out
}

// pageOf is a page of the frontends under the condition of the parent. owner is the entity type
// an error names.
type pageOf struct {
	owner  entity.Type
	in     ingressfrontend.SearchInput
	parent search.Cond
}

// page reads one page under the filter and the condition of the parent, then reads the rest of
// each row.
func (s *Store) page(ctx context.Context, tx pgx.Tx, p pageOf) (query.Result[ingressfrontend.FrontendInfo], error) {
	order, err := search.Resolve(s.spec, s.orders, p.in.Order)
	if err != nil {
		return query.Result[ingressfrontend.FrontendInfo]{}, err
	}
	ids, err := s.searcher.Global(ctx, tx, search.Query{
		Where: search.And(s.filters.Cond(p.in.Filter), p.parent), Order: order, Page: p.in.Page, Skip: p.in.Skip,
		Columns: []schema.AnyCol{schema.IngressFrontendsID},
	})
	if err != nil {
		return query.Result[ingressfrontend.FrontendInfo]{}, err
	}
	out := query.Result[ingressfrontend.FrontendInfo]{Total: ids.Total, HasNext: ids.HasNext, HasPrevious: ids.HasPrevious}
	if len(ids.Items) == 0 {
		return out, nil
	}
	items, err := s.byID(ctx, tx, p.owner, ids.Items)
	if err != nil {
		return query.Result[ingressfrontend.FrontendInfo]{}, err
	}
	byID := make(map[ingressfrontendid.FrontendID]ingressfrontend.FrontendInfo, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	out.Items = make([]ingressfrontend.FrontendInfo, 0, len(ids.Items))
	for _, id := range ids.Items {
		if item, ok := byID[id]; ok {
			out.Items = append(out.Items, item)
		}
	}
	return out, nil
}

// byID reads the frontends of the ids, in no order.
func (s *Store) byID(ctx context.Context, tx pgx.Tx, owner entity.Type, ids []ingressfrontendid.FrontendID) ([]ingressfrontend.FrontendInfo, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := s.q.ListIngressFrontendsByID(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, owner, errcode.Search)
	}
	out := make([]ingressfrontend.FrontendInfo, len(rows))
	for i, r := range rows {
		out[i] = info(r)
	}
	return out, nil
}

func info(r sqlgen.ListIngressFrontendsByIDRow) ingressfrontend.FrontendInfo {
	out := ingressfrontend.FrontendInfo{
		ID:        r.ID,
		IngressID: r.IngressID,
		Target:    entity.RuntimeID{Type: entity.Type(r.EntityType), UUID: r.EntityID},
		AppName:   textOf(r.AppName),
		Group: ingressfrontend.Group{
			ID: r.IngressGatewayGroupID, Name: r.GroupName,
			Purpose: ingressfrontend.GroupPurpose(r.Purpose), Network: ingressfrontend.GroupNetwork(r.Network),
		},
		Subdomain: r.Subdomain, Port: int(r.Port), URL: textOf(r.Url),
		State: ingressfrontend.State(r.State), FailureReason: textOf(r.FailureReason),
		ChangedAt: r.ChangedAt.Time, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.TargetPort.Valid {
		out.TargetPort = new(int(r.TargetPort.Int32))
	}
	if r.GatewayKind != "" {
		out.Gateway = &ingressfrontend.Gateway{
			ID: entity.NewID[ingressgateway.Kind](r.GatewayID), Kind: r.GatewayKind,
			EnvironmentID: entity.NewID[entity.ExecutionEnvironmentKind](r.GatewayEnvironmentID),
		}
	}
	if r.PreviousGroupName != "" {
		out.Previous = &ingressfrontend.PreviousAddress{
			Address: ingressfrontend.Address{
				IngressGatewayGroupID: entity.NewID[ingressgatewaygroup.Kind](r.PreviousGroupID),
				Subdomain:             r.PreviousSubdomain, Port: int(r.PreviousPort),
			},
			GroupName: r.PreviousGroupName, Purpose: ingressfrontend.GroupPurpose(r.PreviousPurpose),
		}
	}
	return out
}

func textOf(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}
