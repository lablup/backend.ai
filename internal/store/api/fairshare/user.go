package fairsharestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/fairshare/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// UserStore runs the operations of the user fair share. It implements the Ops of the API, fairshareapi.UserOps.
type UserStore struct {
	*ops[fairshare.UserShare, fairshare.UserKey]
}

func newUserStore(b *base) (*UserStore, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.UserFairShares, Entity: fairshare.UserShareType(),
		ID: schema.UserFairSharesID, CreatedAt: schema.UserFairSharesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	k := &userKind{
		b: b, spec: spec, searcher: search.New(spec, userScanner{}),
		orders: search.OrderMap[fairshare.OrderField]{
			fairshare.OrderFairShareFactor: search.Col(schema.UserFairSharesFairShareFactor),
			fairshare.OrderCreatedAt:       search.Col(schema.UserFairSharesCreatedAt),
		},
		kit: condKit{
			resourceGroup:  resourceGroupCond(schema.UserFairSharesResourceGroupID),
			project:        idCond(schema.UserFairSharesProjectID, entity.NewID[entity.ProjectKind]),
			user:           idCond(schema.UserFairSharesUserID, entity.NewID[entity.UserKind]),
			factor:         schema.UserFairSharesFairShareFactor,
			lastCalculated: schema.UserFairSharesLastCalculatedAt,
		},
	}
	return &UserStore{ops: &ops[fairshare.UserShare, fairshare.UserKey]{env: b.env, k: k}}, nil
}

// Upsert sets the weight of a user in a project, under the UPDATE of the resource group. The
// row is created when there is none. A user who is not a member of the project is invalid input.
func (s *UserStore) Upsert(ctx context.Context, in fairshare.UpsertUserWeight) (fairshare.UserShare, error) {
	if err := in.Validate(); err != nil {
		return fairshare.UserShare{}, err
	}
	out, err := s.upsert(ctx, in.ResourceGroupID, []weightItem[fairshare.UserKey]{{
		key: fairshare.UserKey{ResourceGroupID: in.ResourceGroupID, UserID: in.UserID, ProjectID: in.ProjectID}, weight: in.Weight,
	}})
	if err != nil {
		return fairshare.UserShare{}, err
	}
	return out[0], nil
}

// AtomicBulkUpsert sets the weights of several users of one resource group in one
// transaction: all or none.
func (s *UserStore) AtomicBulkUpsert(ctx context.Context, in fairshare.BulkUpsertUserWeights) ([]fairshare.UserShare, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	items := make([]weightItem[fairshare.UserKey], len(in.Items))
	for i, it := range in.Items {
		items[i] = weightItem[fairshare.UserKey]{
			key: fairshare.UserKey{ResourceGroupID: in.ResourceGroupID, UserID: it.UserID, ProjectID: it.ProjectID}, weight: it.Weight,
		}
	}
	return s.upsert(ctx, in.ResourceGroupID, items)
}

// userKind is the kind of the user fair share.
type userKind struct {
	b        *base
	spec     *search.Spec
	searcher *search.Searcher[userRow]
	orders   search.OrderMap[fairshare.OrderField]
	kit      condKit
}

// userRow is a user fair share as it is read.
type userRow struct {
	raw
	user    entity.UserID
	project entity.ProjectID
	rank    *int32
}

func (*userKind) shareType() entity.Type { return fairshare.UserShareType() }

func (*userKind) group(k fairshare.UserKey) entity.ResourceGroupID { return k.ResourceGroupID }

func (*userKind) missing(op errcode.Operation) error {
	return errcode.NewEntity(fairshare.UserShareType(), op, errcode.InvalidInput).WithMsg("the user is not a member of the project")
}

func (k *userKind) choose(items []fairshare.UserShare, in fairshare.SearchInput) (query.Result[fairshare.UserShare], error) {
	return fairshare.SelectUsers(items, in)
}

func (k *userKind) slots(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID][]fairshare.Slot, error) {
	rows, err := k.b.q.ListUserShareSlots(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	return slotsByShare(rows, func(r sqlgen.ListUserShareSlotsRow) (uuid.UUID, fairshare.Slot) {
		return r.FairShareID, fairshare.Slot{Name: r.SlotName, Quantity: query.Decimal(r.DecayedUsage)}
	}), nil
}

func (k *userKind) build(ctx context.Context, tx pgx.Tx, rows []userRow) ([]fairshare.UserShare, error) {
	raws := make([]raw, len(rows))
	for i, r := range rows {
		raws[i] = r.raw
	}
	shares, err := k.b.shares(ctx, tx, raws, k)
	if err != nil {
		return nil, err
	}
	out := make([]fairshare.UserShare, len(rows))
	for i, r := range rows {
		out[i] = fairshare.UserShare{Share: shares[i], UserID: r.user, ProjectID: r.project, SchedulingRank: r.rank}
	}
	return out, nil
}

func (k *userKind) list(ctx context.Context, tx pgx.Tx, n narrowing) ([]fairshare.UserShare, error) {
	n = n.nonNil()
	rows, err := k.b.q.ListUserShares(ctx, tx, sqlgen.ListUserSharesParams{ResourceGroupIds: n.groups, ProjectIds: n.projects, UserIds: n.others})
	if err != nil {
		return nil, db.TranslateError(err, k.shareType(), errcode.Read)
	}
	out := make([]userRow, len(rows))
	for i, r := range rows {
		out[i] = userRow{
			raw: rowOf(r.ResourceGroupID, r.FairShareID, rawCols{
				weight: r.Weight, factor: r.FairShareFactor, usage: r.NormalizedUsage, start: r.LookbackStart, end: r.LookbackEnd,
				last: r.LastCalculatedAt, created: r.CreatedAt, updated: r.UpdatedAt,
			}),
			user: entity.NewID[entity.UserKind](r.UserID), project: entity.NewID[entity.ProjectKind](r.ProjectID),
			rank: rankOf(r.SchedulingRank),
		}
	}
	return k.build(ctx, tx, out)
}

func rankOf(n pgtype.Int4) *int32 {
	if !n.Valid {
		return nil
	}
	return &n.Int32
}

func (k *userKind) targets(ctx context.Context, tx pgx.Tx, in fairshare.ScopedSearchInput) ([]fairshare.UserShare, error) {
	return k.list(ctx, tx, narrowing{groups: uuids(in.ResourceGroups), projects: narrow(in.Filter.ProjectID), others: narrow(in.Filter.UserID)})
}

func (k *userKind) one(ctx context.Context, tx pgx.Tx, key fairshare.UserKey) (fairshare.UserShare, bool, error) {
	items, err := k.list(ctx, tx, narrowing{groups: []uuid.UUID{key.ResourceGroupID.UUID()}, projects: []uuid.UUID{key.ProjectID.UUID()}, others: []uuid.UUID{key.UserID.UUID()}})
	if err != nil || len(items) == 0 {
		return fairshare.UserShare{}, false, err
	}
	return items[0], true, nil
}

func (k *userKind) setWeight(ctx context.Context, tx pgx.Tx, key fairshare.UserKey, w *query.Decimal) error {
	n, err := numericOf(w)
	if err != nil {
		return errcode.NewField(k.shareType(), "weight", errcode.Update, errcode.InvalidInput).WithMsg("weight is not a decimal number").Wrap(err)
	}
	err = k.b.q.UpsertUserShareWeight(ctx, tx, sqlgen.UpsertUserShareWeightParams{
		ResourceGroupID: key.ResourceGroupID, UserID: key.UserID, ProjectID: key.ProjectID, Weight: n,
	})
	return db.TranslateError(err, k.shareType(), errcode.Update)
}

func (k *userKind) global(ctx context.Context, tx pgx.Tx, in fairshare.SearchInput) (query.Result[fairshare.UserShare], error) {
	where, err := k.kit.where(ctx, tx, in.Filter)
	if err != nil {
		return query.Result[fairshare.UserShare]{}, err
	}
	order, err := search.Resolve(k.spec, k.orders, in.Order)
	if err != nil {
		return query.Result[fairshare.UserShare]{}, err
	}
	res, err := k.searcher.Global(ctx, tx, search.Query{Where: where, Order: order, Page: in.Page, Skip: in.Skip, Columns: []schema.AnyCol{
		schema.UserFairSharesID, schema.UserFairSharesResourceGroupID, schema.UserFairSharesUserID, schema.UserFairSharesProjectID,
		schema.UserFairSharesWeight, schema.UserFairSharesFairShareFactor, schema.UserFairSharesNormalizedUsage,
		schema.UserFairSharesLookbackStart, schema.UserFairSharesLookbackEnd, schema.UserFairSharesLastCalculatedAt,
		schema.UserFairSharesSchedulingRank, schema.UserFairSharesCreatedAt, schema.UserFairSharesUpdatedAt,
	}})
	if err != nil {
		return query.Result[fairshare.UserShare]{}, err
	}
	items, err := k.build(ctx, tx, res.Items)
	if err != nil {
		return query.Result[fairshare.UserShare]{}, err
	}
	return query.Result[fairshare.UserShare]{Items: items, Total: res.Total, HasNext: res.HasNext, HasPrevious: res.HasPrevious}, nil
}

// userScanner reads the columns of a user fair share row.
type userScanner struct{}

func (userScanner) Scan(r search.Row) (userRow, error) {
	var (
		id   uuid.UUID
		rg   entity.ResourceGroupID
		u    entity.UserID
		p    entity.ProjectID
		n    rawCols
		rank pgtype.Int4
	)
	if err := r.Scan(&id, &rg, &u, &p, &n.weight, &n.factor, &n.usage, &n.start, &n.end, &n.last, &rank, &n.created, &n.updated); err != nil {
		return userRow{}, err
	}
	return userRow{
		raw:  rowOf(rg, uuid.NullUUID{UUID: id, Valid: true}, n),
		user: u, project: p, rank: rankOf(rank),
	}, nil
}
