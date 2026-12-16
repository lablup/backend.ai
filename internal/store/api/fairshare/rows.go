package fairsharestore

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// raw is a fair share row as it is read, or a target with no row (Exists is false).
type raw struct {
	Exists          bool
	ID              uuid.UUID
	ResourceGroup   entity.ResourceGroupID
	Weight          *query.Decimal
	FairShareFactor query.Decimal
	NormalizedUsage query.Decimal
	LookbackStart   *time.Time
	LookbackEnd     *time.Time
	LastCalculated  *time.Time
	CreatedAt       *time.Time
	UpdatedAt       *time.Time
}

// rawCols are the columns of a fair share row of a LEFT JOIN, all NULL for a target with no row.
type rawCols struct {
	weight, factor, usage  pgtype.Numeric
	start, end             pgtype.Date
	last, created, updated pgtype.Timestamptz
}

// rowOf builds the raw of a row of a LEFT JOIN: id is not valid for a target with no row.
func rowOf(rg entity.ResourceGroupID, id uuid.NullUUID, n rawCols) raw {
	r := raw{ResourceGroup: rg, Exists: id.Valid, ID: id.UUID}
	if !r.Exists {
		return r
	}
	r.Weight = decimalOf(n.weight)
	if f := decimalOf(n.factor); f != nil {
		r.FairShareFactor = *f
	}
	if u := decimalOf(n.usage); u != nil {
		r.NormalizedUsage = *u
	}
	r.LookbackStart, r.LookbackEnd = dateOf(n.start), dateOf(n.end)
	r.LastCalculated, r.CreatedAt, r.UpdatedAt = stampOf(n.last), stampOf(n.created), stampOf(n.updated)
	return r
}

// decimalOf is the text of a numeric value, nil for NULL.
func decimalOf(n pgtype.Numeric) *query.Decimal {
	if !n.Valid {
		return nil
	}
	v, err := n.Value()
	if err != nil {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return nil
	}
	d := query.Decimal(s)
	return &d
}

func dateOf(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := d.Time.UTC()
	return &t
}

func stampOf(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// numericOf is the numeric value of a weight, NULL for no weight.
func numericOf(w *query.Decimal) (pgtype.Numeric, error) {
	var n pgtype.Numeric
	if w == nil {
		return n, nil
	}
	if err := n.Scan(string(*w)); err != nil {
		return n, err
	}
	return n, nil
}

// slotReader reads the slot rows of the fair shares of one table.
type slotReader interface {
	shareType() entity.Type
	slots(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID][]fairshare.Slot, error)
}

// shares builds the Share of each row: the usage by slot of the rows that exist and the
// effective weight, which is the weight of the row or the default weight of the scheduling
// profile of its resource group.
func (s *base) shares(ctx context.Context, tx pgx.Tx, rows []raw, sr slotReader) ([]fairshare.Share, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	t := sr.shareType()
	var ids []uuid.UUID
	groups := make([]uuid.UUID, 0, len(rows))
	seen := map[entity.ResourceGroupID]bool{}
	for _, r := range rows {
		if r.Exists {
			ids = append(ids, r.ID)
		}
		if !seen[r.ResourceGroup] {
			seen[r.ResourceGroup] = true
			groups = append(groups, r.ResourceGroup.UUID())
		}
	}
	slots := map[uuid.UUID][]fairshare.Slot{}
	if len(ids) > 0 {
		var err error
		if slots, err = sr.slots(ctx, tx, ids); err != nil {
			return nil, db.TranslateError(err, t, errcode.Read)
		}
	}
	defaults, err := s.q.ListShareDefaultWeights(ctx, tx, groups)
	if err != nil {
		return nil, db.TranslateError(err, t, errcode.Read)
	}
	byGroup := make(map[entity.ResourceGroupID]query.Decimal, len(defaults))
	for _, d := range defaults {
		byGroup[d.ResourceGroupID] = query.Decimal(d.DefaultWeight)
	}
	out := make([]fairshare.Share, len(rows))
	for i, r := range rows {
		w, ok := byGroup[r.ResourceGroup]
		if !ok {
			return nil, errcode.NewEntity(t, errcode.Read, errcode.NotFound).WithMsg("the resource group has no scheduling profile")
		}
		out[i] = r.share(w, slots[r.ID])
	}
	return out, nil
}

// share is the Share of the row: the defaults for a target with no row.
func (r raw) share(defaultWeight query.Decimal, slots []fairshare.Slot) fairshare.Share {
	s := fairshare.Share{ResourceGroupID: r.ResourceGroup, EffectiveWeight: defaultWeight, Snapshot: fairshare.DefaultSnapshot()}
	if !r.Exists {
		return s
	}
	s.Weight = r.Weight
	if r.Weight != nil {
		s.EffectiveWeight = *r.Weight
	}
	s.Snapshot = fairshare.Snapshot{
		FairShareFactor: r.FairShareFactor, NormalizedUsage: r.NormalizedUsage, TotalDecayedUsage: slots,
		LookbackStart: r.LookbackStart, LookbackEnd: r.LookbackEnd, LastCalculatedAt: r.LastCalculated,
	}
	s.CreatedAt, s.UpdatedAt = r.CreatedAt, r.UpdatedAt
	return s
}

// slotsByShare groups slot rows, given as the id of the fair share and the slot, by fair share in the order of the slot name.
func slotsByShare[R any](rows []R, fields func(R) (uuid.UUID, fairshare.Slot)) map[uuid.UUID][]fairshare.Slot {
	out := map[uuid.UUID][]fairshare.Slot{}
	for _, r := range rows {
		id, slot := fields(r)
		out[id] = append(out[id], slot)
	}
	for _, list := range out {
		slices.SortFunc(list, func(a, b fairshare.Slot) int { return cmp.Compare(a.Name, b.Name) })
	}
	return out
}

// narrowing limits the targets a kind reads: the resource groups and the ids of the targets. A
// list that is empty does not limit.
type narrowing struct {
	groups, projects, others []uuid.UUID
}

// nonNil gives the lists as the queries read them: a nil list is sent as NULL, which the
// empty-list test of the queries does not take as empty.
func (n narrowing) nonNil() narrowing {
	return narrowing{groups: orEmpty(n.groups), projects: orEmpty(n.projects), others: orEmpty(n.others)}
}

func orEmpty(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}
