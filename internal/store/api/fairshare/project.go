package fairsharestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/fairshare/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ProjectStore runs the operations of the project fair share. It implements the Ops of the API, fairshareapi.ProjectOps.
type ProjectStore struct {
	*ops[fairshare.ProjectShare, fairshare.ProjectKey]
}

func newProjectStore(b *base) (*ProjectStore, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ProjectFairShares, Entity: fairshare.ProjectShareType(),
		ID: schema.ProjectFairSharesID, CreatedAt: schema.ProjectFairSharesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	k := &projectKind{
		b: b, spec: spec, searcher: search.New(spec, projectScanner{}),
		orders: search.OrderMap[fairshare.OrderField]{
			fairshare.OrderFairShareFactor: search.Col(schema.ProjectFairSharesFairShareFactor),
			fairshare.OrderCreatedAt:       search.Col(schema.ProjectFairSharesCreatedAt),
		},
	}
	k.kit = condKit{
		resourceGroup:  resourceGroupCond(schema.ProjectFairSharesResourceGroupID),
		domain:         k.domainCond,
		project:        idCond(schema.ProjectFairSharesProjectID, entity.NewID[entity.ProjectKind]),
		factor:         schema.ProjectFairSharesFairShareFactor,
		lastCalculated: schema.ProjectFairSharesLastCalculatedAt,
	}
	return &ProjectStore{ops: &ops[fairshare.ProjectShare, fairshare.ProjectKey]{env: b.env, k: k}}, nil
}

// Upsert sets the weight of a project, under the UPDATE of the resource group. The row is
// created when there is none, and a project that does not exist is NotFound.
func (s *ProjectStore) Upsert(ctx context.Context, in fairshare.UpsertProjectWeight) (fairshare.ProjectShare, error) {
	if err := in.Validate(); err != nil {
		return fairshare.ProjectShare{}, err
	}
	out, err := s.upsert(ctx, in.ResourceGroupID, []weightItem[fairshare.ProjectKey]{{
		key: fairshare.ProjectKey{ResourceGroupID: in.ResourceGroupID, ProjectID: in.ProjectID}, weight: in.Weight,
	}})
	if err != nil {
		return fairshare.ProjectShare{}, err
	}
	return out[0], nil
}

// AtomicBulkUpsert sets the weights of several projects of one resource group in one
// transaction: all or none.
func (s *ProjectStore) AtomicBulkUpsert(ctx context.Context, in fairshare.BulkUpsertProjectWeights) ([]fairshare.ProjectShare, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	items := make([]weightItem[fairshare.ProjectKey], len(in.Items))
	for i, it := range in.Items {
		items[i] = weightItem[fairshare.ProjectKey]{key: fairshare.ProjectKey{ResourceGroupID: in.ResourceGroupID, ProjectID: it.ProjectID}, weight: it.Weight}
	}
	return s.upsert(ctx, in.ResourceGroupID, items)
}

// projectKind is the kind of the project fair share.
type projectKind struct {
	b        *base
	spec     *search.Spec
	searcher *search.Searcher[projectRow]
	orders   search.OrderMap[fairshare.OrderField]
	kit      condKit
}

// projectRow is a project fair share as it is read; domain is the domain of the project.
type projectRow struct {
	raw
	project entity.ProjectID
	domain  entity.DomainID
}

func (*projectKind) shareType() entity.Type { return fairshare.ProjectShareType() }

func (*projectKind) group(k fairshare.ProjectKey) entity.ResourceGroupID { return k.ResourceGroupID }

func (*projectKind) missing(op errcode.Operation) error {
	return errcode.NewEntity(fairshare.ProjectShareType(), op, errcode.NotFound).WithMsg("the project does not exist")
}

func (k *projectKind) choose(items []fairshare.ProjectShare, in fairshare.SearchInput) (query.Result[fairshare.ProjectShare], error) {
	return fairshare.SelectProjects(items, in)
}

func (k *projectKind) slots(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID][]fairshare.Slot, error) {
	rows, err := k.b.q.ListProjectShareSlots(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	return slotsByShare(rows, func(r sqlgen.ListProjectShareSlotsRow) (uuid.UUID, fairshare.Slot) {
		return r.FairShareID, fairshare.Slot{Name: r.SlotName, Quantity: query.Decimal(r.DecayedUsage)}
	}), nil
}

func (k *projectKind) build(ctx context.Context, tx pgx.Tx, rows []projectRow) ([]fairshare.ProjectShare, error) {
	raws := make([]raw, len(rows))
	for i, r := range rows {
		raws[i] = r.raw
	}
	shares, err := k.b.shares(ctx, tx, raws, k)
	if err != nil {
		return nil, err
	}
	out := make([]fairshare.ProjectShare, len(rows))
	for i, r := range rows {
		out[i] = fairshare.ProjectShare{Share: shares[i], ProjectID: r.project, DomainID: r.domain}
	}
	return out, nil
}

func (k *projectKind) list(ctx context.Context, tx pgx.Tx, n narrowing) ([]fairshare.ProjectShare, error) {
	n = n.nonNil()
	rows, err := k.b.q.ListProjectShares(ctx, tx, sqlgen.ListProjectSharesParams{ResourceGroupIds: n.groups, ProjectIds: n.projects, DomainIds: n.others})
	if err != nil {
		return nil, db.TranslateError(err, k.shareType(), errcode.Read)
	}
	out := make([]projectRow, len(rows))
	for i, r := range rows {
		out[i] = projectRow{
			raw: rowOf(r.ResourceGroupID, r.FairShareID, rawCols{
				weight: r.Weight, factor: r.FairShareFactor, usage: r.NormalizedUsage, start: r.LookbackStart, end: r.LookbackEnd,
				last: r.LastCalculatedAt, created: r.CreatedAt, updated: r.UpdatedAt,
			}),
			project: r.ProjectID, domain: r.DomainID,
		}
	}
	return k.build(ctx, tx, out)
}

func (k *projectKind) targets(ctx context.Context, tx pgx.Tx, in fairshare.ScopedSearchInput) ([]fairshare.ProjectShare, error) {
	return k.list(ctx, tx, narrowing{groups: uuids(in.ResourceGroups), projects: narrow(in.Filter.ProjectID), others: narrow(in.Filter.DomainID)})
}

func (k *projectKind) one(ctx context.Context, tx pgx.Tx, key fairshare.ProjectKey) (fairshare.ProjectShare, bool, error) {
	items, err := k.list(ctx, tx, narrowing{groups: []uuid.UUID{key.ResourceGroupID.UUID()}, projects: []uuid.UUID{key.ProjectID.UUID()}})
	if err != nil || len(items) == 0 {
		return fairshare.ProjectShare{}, false, err
	}
	return items[0], true, nil
}

func (k *projectKind) setWeight(ctx context.Context, tx pgx.Tx, key fairshare.ProjectKey, w *query.Decimal) error {
	n, err := numericOf(w)
	if err != nil {
		return errcode.NewField(k.shareType(), "weight", errcode.Update, errcode.InvalidInput).WithMsg("weight is not a decimal number").Wrap(err)
	}
	err = k.b.q.UpsertProjectShareWeight(ctx, tx, sqlgen.UpsertProjectShareWeightParams{ResourceGroupID: key.ResourceGroupID, ProjectID: key.ProjectID, Weight: n})
	return db.TranslateError(err, k.shareType(), errcode.Update)
}

// domainCond is the condition of a filter on the domain of the project: the projects of the
// domains it names, which a project fair share table has no column for.
func (k *projectKind) domainCond(ctx context.Context, tx pgx.Tx, f *query.UUIDFilter) (search.Cond, error) {
	var failed error
	cond := idOps(f, func(domains []uuid.UUID) search.Cond {
		ids, err := k.b.q.ListProjectsOfDomains(ctx, tx, domains)
		if err != nil {
			failed = db.TranslateError(err, k.shareType(), errcode.Search)
			return search.Cond{}
		}
		return search.In(schema.ProjectFairSharesProjectID, ids)
	})
	return cond, failed
}

func (k *projectKind) global(ctx context.Context, tx pgx.Tx, in fairshare.SearchInput) (query.Result[fairshare.ProjectShare], error) {
	where, err := k.kit.where(ctx, tx, in.Filter)
	if err != nil {
		return query.Result[fairshare.ProjectShare]{}, err
	}
	order, err := search.Resolve(k.spec, k.orders, in.Order)
	if err != nil {
		return query.Result[fairshare.ProjectShare]{}, err
	}
	res, err := k.searcher.Global(ctx, tx, search.Query{Where: where, Order: order, Page: in.Page, Skip: in.Skip, Columns: []schema.AnyCol{
		schema.ProjectFairSharesID, schema.ProjectFairSharesResourceGroupID, schema.ProjectFairSharesProjectID,
		schema.ProjectFairSharesWeight, schema.ProjectFairSharesFairShareFactor, schema.ProjectFairSharesNormalizedUsage,
		schema.ProjectFairSharesLookbackStart, schema.ProjectFairSharesLookbackEnd, schema.ProjectFairSharesLastCalculatedAt,
		schema.ProjectFairSharesCreatedAt, schema.ProjectFairSharesUpdatedAt,
	}})
	if err != nil {
		return query.Result[fairshare.ProjectShare]{}, err
	}
	if err := k.withDomains(ctx, tx, res.Items); err != nil {
		return query.Result[fairshare.ProjectShare]{}, err
	}
	items, err := k.build(ctx, tx, res.Items)
	if err != nil {
		return query.Result[fairshare.ProjectShare]{}, err
	}
	return query.Result[fairshare.ProjectShare]{Items: items, Total: res.Total, HasNext: res.HasNext, HasPrevious: res.HasPrevious}, nil
}

// withDomains sets the domain of the project of each row.
func (k *projectKind) withDomains(ctx context.Context, tx pgx.Tx, rows []projectRow) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.project.UUID()
	}
	found, err := k.b.q.ListProjectDomains(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, k.shareType(), errcode.Search)
	}
	domains := make(map[entity.ProjectID]entity.DomainID, len(found))
	for _, f := range found {
		domains[f.ID] = f.DomainID
	}
	for i := range rows {
		rows[i].domain = domains[rows[i].project]
	}
	return nil
}

// projectScanner reads the columns of a project fair share row.
type projectScanner struct{}

func (projectScanner) Scan(r search.Row) (projectRow, error) {
	var (
		id uuid.UUID
		rg entity.ResourceGroupID
		p  entity.ProjectID
		n  rawCols
	)
	if err := r.Scan(&id, &rg, &p, &n.weight, &n.factor, &n.usage, &n.start, &n.end, &n.last, &n.created, &n.updated); err != nil {
		return projectRow{}, err
	}
	return projectRow{
		raw:     rowOf(rg, uuid.NullUUID{UUID: id, Valid: true}, n),
		project: p,
	}, nil
}
