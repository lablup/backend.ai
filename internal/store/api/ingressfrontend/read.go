package ingressfrontendstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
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

// GetFrontend reads one frontend with the READ of its target. It reads from the primary and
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
	row, err := r.s.q.GetIngressFrontendTarget(ctx, tx, r.id)
	if err != nil {
		return nil, db.TranslateError(err, ingressfrontendid.Kind{}.FieldType(), errcode.Read)
	}
	return []entity.RuntimeID{{Type: entity.Type(row.EntityType), UUID: row.EntityID}}, nil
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
// it. A target that does not exist and one the acting user may not read are the same Forbidden.
func (s *Store) SearchOfTarget(ctx context.Context, target entity.RuntimeID, in ingressfrontend.SearchInput) (query.Result[ingressfrontend.FrontendInfo], error) {
	return pipeline.Read(ctx, s.env, targetRead{s: s, target: target, in: in})
}

type targetRead struct {
	s      *Store
	target entity.RuntimeID
	in     ingressfrontend.SearchInput
}

func (r targetRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: ingressfrontend.SearchOfTargetOperation(r.target.Type), ID: r.target}
}

func (targetRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r targetRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[ingressfrontend.FrontendInfo], error) {
	ingresses, err := r.s.q.ListIngressesOfTarget(ctx, tx, sqlgen.ListIngressesOfTargetParams{
		EntityType: string(r.target.Type), EntityID: r.target.UUID,
	})
	if err != nil {
		return query.Result[ingressfrontend.FrontendInfo]{}, db.TranslateError(err, r.target.Type, errcode.Search)
	}
	return r.s.page(ctx, tx, pageOf{owner: r.target.Type, in: r.in, parent: search.In(schema.IngressFrontendsIngressID, ingresses)})
}

// SearchOfGroup reads one page of the frontends of an ingress gateway group, with the READ of the group.
// A frontend whose target the acting user may not read is left out before the page is cut.
func (s *Store) SearchOfGroup(ctx context.Context, group ingressgatewaygroup.IngressGatewayGroupID, in ingressfrontend.SearchInput) (query.Result[ingressfrontend.FrontendInfo], error) {
	res, err := pipeline.ReadNested(ctx, s.env, groupRead{s: s, group: group, in: in})
	if err != nil {
		return query.Result[ingressfrontend.FrontendInfo]{}, err
	}
	if len(res.Failed) > 0 {
		return query.Result[ingressfrontend.FrontendInfo]{}, res.Failed[0].Err
	}
	return res.Successes[0], nil
}

type groupRead struct {
	s     *Store
	group ingressgatewaygroup.IngressGatewayGroupID
	in    ingressfrontend.SearchInput
}

func (groupRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: ingressfrontend.SearchOfGroupOperation()}
}

func (groupRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r groupRead) Parents() []ingressgatewaygroup.IngressGatewayGroupID {
	return []ingressgatewaygroup.IngressGatewayGroupID{r.group}
}

func (r groupRead) Targets(ctx context.Context, tx pgx.Tx, _ []ingressgatewaygroup.IngressGatewayGroupID) ([]entity.RuntimeID, error) {
	rows, err := r.s.q.ListIngressFrontendTargetsOfGroup(ctx, tx, r.group)
	if err != nil {
		return nil, db.TranslateError(err, ingressgatewaygroup.Kind{}.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(rows))
	for i, row := range rows {
		out[i] = entity.RuntimeID{Type: entity.Type(row.EntityType), UUID: row.EntityID}
	}
	return out, nil
}

func (r groupRead) Read(ctx context.Context, tx pgx.Tx, _ []ingressgatewaygroup.IngressGatewayGroupID, readable pipeline.Readable) ([]query.Result[ingressfrontend.FrontendInfo], error) {
	typ := ingressgatewaygroup.Kind{}.Type()
	where := search.Eq(schema.IngressFrontendsIngressGatewayGroupID, r.group)
	if !readable.All {
		types, targets := make([]string, len(readable.IDs)), make([]uuid.UUID, len(readable.IDs))
		for i, id := range readable.IDs {
			types[i], targets[i] = string(id.Type), id.UUID
		}
		ids, err := r.s.q.ListIngressFrontendsOfGroupTargets(ctx, tx, sqlgen.ListIngressFrontendsOfGroupTargetsParams{
			IngressGatewayGroupID: r.group, EntityTypes: types, EntityIds: targets,
		})
		if err != nil {
			return nil, db.TranslateError(err, typ, errcode.Search)
		}
		where = search.And(where, search.In(schema.IngressFrontendsID, ids))
	}
	res, err := r.s.page(ctx, tx, pageOf{owner: typ, in: r.in, parent: where})
	if err != nil {
		return nil, err
	}
	return []query.Result[ingressfrontend.FrontendInfo]{res}, nil
}

// SearchOfProject reads one page of the frontends of the sessions and deployments of a project,
// with the READ of the project. A frontend whose target the acting user may not read is left out
// before the page is cut.
func (s *Store) SearchOfProject(ctx context.Context, project entity.ProjectID, in ingressfrontend.SearchInput) (query.Result[ingressfrontend.FrontendInfo], error) {
	res, err := pipeline.ReadNested(ctx, s.env, projectRead{s: s, project: project, in: in})
	if err != nil {
		return query.Result[ingressfrontend.FrontendInfo]{}, err
	}
	if len(res.Failed) > 0 {
		return query.Result[ingressfrontend.FrontendInfo]{}, res.Failed[0].Err
	}
	return res.Successes[0], nil
}

type projectRead struct {
	s       *Store
	project entity.ProjectID
	in      ingressfrontend.SearchInput
}

func (projectRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: ingressfrontend.SearchOfProjectOperation()}
}

func (projectRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r projectRead) Parents() []entity.ProjectID { return []entity.ProjectID{r.project} }

func (r projectRead) Targets(ctx context.Context, tx pgx.Tx, _ []entity.ProjectID) ([]entity.RuntimeID, error) {
	rows, err := r.ingresses(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := make([]entity.RuntimeID, len(rows))
	for i, row := range rows {
		out[i] = entity.RuntimeID{Type: entity.Type(row.EntityType), UUID: row.EntityID}
	}
	return out, nil
}

func (r projectRead) Read(ctx context.Context, tx pgx.Tx, _ []entity.ProjectID, readable pipeline.Readable) ([]query.Result[ingressfrontend.FrontendInfo], error) {
	rows, err := r.ingresses(ctx, tx)
	if err != nil {
		return nil, err
	}
	allowed := make(map[entity.RuntimeID]bool, len(readable.IDs))
	for _, id := range readable.IDs {
		allowed[id] = true
	}
	ingresses := make([]ingress.IngressID, 0, len(rows))
	for _, row := range rows {
		if readable.All || allowed[entity.RuntimeID{Type: entity.Type(row.EntityType), UUID: row.EntityID}] {
			ingresses = append(ingresses, row.IngressID)
		}
	}
	res, err := r.s.page(ctx, tx, pageOf{owner: entity.ProjectKind{}.Type(), in: r.in, parent: search.In(schema.IngressFrontendsIngressID, ingresses)})
	if err != nil {
		return nil, err
	}
	return []query.Result[ingressfrontend.FrontendInfo]{res}, nil
}

// ingresses reads the ingresses of the sessions and deployments of the project, by the project of
// their rows.
func (r projectRead) ingresses(ctx context.Context, tx pgx.Tx) ([]sqlgen.ListIngressesOfProjectRow, error) {
	rows, err := r.s.q.ListIngressesOfProject(ctx, tx, r.project)
	if err != nil {
		return nil, db.TranslateError(err, entity.ProjectKind{}.Type(), errcode.Search)
	}
	return rows, nil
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
	return out
}

func textOf(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}
