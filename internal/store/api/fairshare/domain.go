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

// DomainStore runs the operations of the domain fair share. It implements the Ops of the API, fairshareapi.DomainOps.
type DomainStore struct {
	*ops[fairshare.DomainShare, fairshare.DomainKey]
}

func newDomainStore(b *base) (*DomainStore, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.DomainFairShares, Entity: fairshare.DomainShareType(),
		ID: schema.DomainFairSharesID, CreatedAt: schema.DomainFairSharesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	k := &domainKind{
		b: b, spec: spec, searcher: search.New(spec, domainScanner{}),
		orders: search.OrderMap[fairshare.OrderField]{
			fairshare.OrderFairShareFactor: search.Col(schema.DomainFairSharesFairShareFactor),
			fairshare.OrderCreatedAt:       search.Col(schema.DomainFairSharesCreatedAt),
		},
		kit: condKit{
			resourceGroup:  resourceGroupCond(schema.DomainFairSharesResourceGroupID),
			domain:         idCond(schema.DomainFairSharesDomainID, entity.NewID[entity.DomainKind]),
			factor:         schema.DomainFairSharesFairShareFactor,
			lastCalculated: schema.DomainFairSharesLastCalculatedAt,
		},
	}
	return &DomainStore{ops: &ops[fairshare.DomainShare, fairshare.DomainKey]{env: b.env, k: k}}, nil
}

// Upsert sets the weight of a domain, under the UPDATE of the resource group. The row is
// created when there is none, and a domain that does not exist is NotFound.
func (s *DomainStore) Upsert(ctx context.Context, in fairshare.UpsertDomainWeight) (fairshare.DomainShare, error) {
	if err := in.Validate(); err != nil {
		return fairshare.DomainShare{}, err
	}
	out, err := s.upsert(ctx, in.ResourceGroupID, []weightItem[fairshare.DomainKey]{{
		key: fairshare.DomainKey{ResourceGroupID: in.ResourceGroupID, DomainID: in.DomainID}, weight: in.Weight,
	}})
	if err != nil {
		return fairshare.DomainShare{}, err
	}
	return out[0], nil
}

// AtomicBulkUpsert sets the weights of several domains of one resource group in one
// transaction: all or none.
func (s *DomainStore) AtomicBulkUpsert(ctx context.Context, in fairshare.BulkUpsertDomainWeights) ([]fairshare.DomainShare, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	items := make([]weightItem[fairshare.DomainKey], len(in.Items))
	for i, it := range in.Items {
		items[i] = weightItem[fairshare.DomainKey]{key: fairshare.DomainKey{ResourceGroupID: in.ResourceGroupID, DomainID: it.DomainID}, weight: it.Weight}
	}
	return s.upsert(ctx, in.ResourceGroupID, items)
}

// domainKind is the kind of the domain fair share.
type domainKind struct {
	b        *base
	spec     *search.Spec
	searcher *search.Searcher[domainRow]
	orders   search.OrderMap[fairshare.OrderField]
	kit      condKit
}

// domainRow is a domain fair share as it is read.
type domainRow struct {
	raw
	domain entity.DomainID
}

func (*domainKind) shareType() entity.Type { return fairshare.DomainShareType() }

func (*domainKind) group(k fairshare.DomainKey) entity.ResourceGroupID { return k.ResourceGroupID }

func (*domainKind) missing(op errcode.Operation) error {
	return errcode.NewEntity(fairshare.DomainShareType(), op, errcode.NotFound).WithMsg("the domain does not exist")
}

func (k *domainKind) choose(items []fairshare.DomainShare, in fairshare.SearchInput) (query.Result[fairshare.DomainShare], error) {
	return fairshare.SelectDomains(items, in)
}

func (k *domainKind) slots(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID][]fairshare.Slot, error) {
	rows, err := k.b.q.ListDomainShareSlots(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	return slotsByShare(rows, func(r sqlgen.ListDomainShareSlotsRow) (uuid.UUID, fairshare.Slot) {
		return r.FairShareID, fairshare.Slot{Name: r.SlotName, Quantity: query.Decimal(r.DecayedUsage)}
	}), nil
}

func (k *domainKind) build(ctx context.Context, tx pgx.Tx, rows []domainRow) ([]fairshare.DomainShare, error) {
	raws := make([]raw, len(rows))
	for i, r := range rows {
		raws[i] = r.raw
	}
	shares, err := k.b.shares(ctx, tx, raws, k)
	if err != nil {
		return nil, err
	}
	out := make([]fairshare.DomainShare, len(rows))
	for i, r := range rows {
		out[i] = fairshare.DomainShare{Share: shares[i], DomainID: r.domain}
	}
	return out, nil
}

func (k *domainKind) list(ctx context.Context, tx pgx.Tx, n narrowing) ([]fairshare.DomainShare, error) {
	n = n.nonNil()
	rows, err := k.b.q.ListDomainShares(ctx, tx, sqlgen.ListDomainSharesParams{ResourceGroupIds: n.groups, DomainIds: n.others})
	if err != nil {
		return nil, db.TranslateError(err, k.shareType(), errcode.Read)
	}
	out := make([]domainRow, len(rows))
	for i, r := range rows {
		out[i] = domainRow{
			raw: rowOf(r.ResourceGroupID, r.FairShareID, rawCols{
				weight: r.Weight, factor: r.FairShareFactor, usage: r.NormalizedUsage, start: r.LookbackStart, end: r.LookbackEnd,
				last: r.LastCalculatedAt, created: r.CreatedAt, updated: r.UpdatedAt,
			}),
			domain: r.DomainID,
		}
	}
	return k.build(ctx, tx, out)
}

func (k *domainKind) targets(ctx context.Context, tx pgx.Tx, in fairshare.ScopedSearchInput) ([]fairshare.DomainShare, error) {
	return k.list(ctx, tx, narrowing{groups: uuids(in.ResourceGroups), others: narrow(in.Filter.DomainID)})
}

func (k *domainKind) one(ctx context.Context, tx pgx.Tx, key fairshare.DomainKey) (fairshare.DomainShare, bool, error) {
	items, err := k.list(ctx, tx, narrowing{groups: []uuid.UUID{key.ResourceGroupID.UUID()}, others: []uuid.UUID{key.DomainID.UUID()}})
	if err != nil || len(items) == 0 {
		return fairshare.DomainShare{}, false, err
	}
	return items[0], true, nil
}

func (k *domainKind) setWeight(ctx context.Context, tx pgx.Tx, key fairshare.DomainKey, w *query.Decimal) error {
	n, err := numericOf(w)
	if err != nil {
		return errcode.NewField(k.shareType(), "weight", errcode.Update, errcode.InvalidInput).WithMsg("weight is not a decimal number").Wrap(err)
	}
	err = k.b.q.UpsertDomainShareWeight(ctx, tx, sqlgen.UpsertDomainShareWeightParams{ResourceGroupID: key.ResourceGroupID, DomainID: key.DomainID, Weight: n})
	return db.TranslateError(err, k.shareType(), errcode.Update)
}

func (k *domainKind) global(ctx context.Context, tx pgx.Tx, in fairshare.SearchInput) (query.Result[fairshare.DomainShare], error) {
	where, err := k.kit.where(ctx, tx, in.Filter)
	if err != nil {
		return query.Result[fairshare.DomainShare]{}, err
	}
	order, err := search.Resolve(k.spec, k.orders, in.Order)
	if err != nil {
		return query.Result[fairshare.DomainShare]{}, err
	}
	res, err := k.searcher.Global(ctx, tx, search.Query{Where: where, Order: order, Page: in.Page, Skip: in.Skip, Columns: []schema.AnyCol{
		schema.DomainFairSharesID, schema.DomainFairSharesResourceGroupID, schema.DomainFairSharesDomainID,
		schema.DomainFairSharesWeight, schema.DomainFairSharesFairShareFactor, schema.DomainFairSharesNormalizedUsage,
		schema.DomainFairSharesLookbackStart, schema.DomainFairSharesLookbackEnd, schema.DomainFairSharesLastCalculatedAt,
		schema.DomainFairSharesCreatedAt, schema.DomainFairSharesUpdatedAt,
	}})
	if err != nil {
		return query.Result[fairshare.DomainShare]{}, err
	}
	items, err := k.build(ctx, tx, res.Items)
	if err != nil {
		return query.Result[fairshare.DomainShare]{}, err
	}
	return query.Result[fairshare.DomainShare]{Items: items, Total: res.Total, HasNext: res.HasNext, HasPrevious: res.HasPrevious}, nil
}

// domainScanner reads the columns of a domain fair share row.
type domainScanner struct{}

func (domainScanner) Scan(r search.Row) (domainRow, error) {
	var (
		id uuid.UUID
		rg entity.ResourceGroupID
		d  entity.DomainID
		n  rawCols
	)
	if err := r.Scan(&id, &rg, &d, &n.weight, &n.factor, &n.usage, &n.start, &n.end, &n.last, &n.created, &n.updated); err != nil {
		return domainRow{}, err
	}
	return domainRow{
		raw:    rowOf(rg, uuid.NullUUID{UUID: id, Valid: true}, n),
		domain: d,
	}, nil
}
