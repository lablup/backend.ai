package fairshare

import (
	"bytes"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxLimit is the most fair shares a page of a scoped search holds.
const MaxLimit = 100

// attrs is what a filter and an order read of a fair share.
type attrs struct {
	t              entity.Type
	resourceGroup  uuid.UUID
	domain         *uuid.UUID
	project        *uuid.UUID
	user           *uuid.UUID
	factor         query.Decimal
	lastCalculated *time.Time
	createdAt      *time.Time
	// key is the target of the fair share, the last key of every order.
	key []byte
}

func uuidPtr(id uuid.UUID) *uuid.UUID { return &id }

func (s Share) attrs(t entity.Type, key ...uuid.UUID) attrs {
	a := attrs{t: t, resourceGroup: s.ResourceGroupID.UUID(), factor: s.Snapshot.FairShareFactor,
		lastCalculated: s.Snapshot.LastCalculatedAt, createdAt: s.CreatedAt}
	for _, k := range key {
		a.key = append(a.key, k[:]...)
	}
	return a
}

func (s DomainShare) attrs() attrs {
	a := s.Share.attrs(DomainShareType(), s.DomainID.UUID())
	a.domain = uuidPtr(s.DomainID.UUID())
	return a
}

func (s ProjectShare) attrs() attrs {
	a := s.Share.attrs(ProjectShareType(), s.ProjectID.UUID())
	a.domain, a.project = uuidPtr(s.DomainID.UUID()), uuidPtr(s.ProjectID.UUID())
	return a
}

func (s UserShare) attrs() attrs {
	a := s.Share.attrs(UserShareType(), s.UserID.UUID(), s.ProjectID.UUID())
	a.user, a.project = uuidPtr(s.UserID.UUID()), uuidPtr(s.ProjectID.UUID())
	return a
}

func invalidFilter(t entity.Type, msg string) error {
	return errcode.NewEntity(t, errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// matches reports whether the fair share a satisfies the filter. A filter with no condition,
// or a condition with no operator, is invalid input, as it is in the search of the rows.
func (f Filter) matches(a attrs) (bool, error) {
	if f.isEmpty() {
		return false, invalidFilter(a.t, "a filter has no condition")
	}
	conds := []func() (bool, error){
		func() (bool, error) { return matchUUID(a.t, f.ResourceGroupID, &a.resourceGroup) },
		func() (bool, error) { return matchUUID(a.t, f.DomainID, a.domain) },
		func() (bool, error) { return matchUUID(a.t, f.ProjectID, a.project) },
		func() (bool, error) { return matchUUID(a.t, f.UserID, a.user) },
		func() (bool, error) { return matchDecimal(a.t, f.FairShareFactor, a.factor) },
		func() (bool, error) { return matchTime(a.t, f.LastCalculatedAt, a.lastCalculated) },
	}
	for _, c := range conds {
		ok, err := c()
		if err != nil || !ok {
			return false, err
		}
	}
	for _, g := range f.And {
		ok, err := g.matches(a)
		if err != nil || !ok {
			return false, err
		}
	}
	if len(f.Or) > 0 {
		matched := false
		for _, g := range f.Or {
			ok, err := g.matches(a)
			if err != nil {
				return false, err
			}
			matched = matched || ok
		}
		if !matched {
			return false, nil
		}
	}
	for _, g := range f.Not {
		ok, err := g.matches(a)
		if err != nil || ok {
			return false, err
		}
	}
	return true, nil
}

func (f Filter) isEmpty() bool {
	return f.ResourceGroupID == nil && f.DomainID == nil && f.ProjectID == nil && f.UserID == nil &&
		f.FairShareFactor == nil && f.LastCalculatedAt == nil && f.And == nil && f.Or == nil && f.Not == nil
}

// IsZero reports whether the filter sets nothing, the filter of a search with none.
func (f Filter) IsZero() bool { return f.isEmpty() }

func matchUUID(t entity.Type, f *query.UUIDFilter, v *uuid.UUID) (bool, error) {
	if f == nil {
		return true, nil
	}
	if f.Equals == nil && f.NotEquals == nil && f.In == nil && f.NotIn == nil {
		return false, invalidFilter(t, "a uuid filter has no operator")
	}
	if v == nil {
		return false, invalidFilter(t, "the filter names an id this fair share has not")
	}
	ok := true
	if f.Equals != nil {
		ok = ok && *f.Equals == *v
	}
	if f.NotEquals != nil {
		ok = ok && *f.NotEquals != *v
	}
	if f.In != nil {
		ok = ok && slices.Contains(f.In, *v)
	}
	if f.NotIn != nil {
		ok = ok && !slices.Contains(f.NotIn, *v)
	}
	return ok, nil
}

func ratOf(t entity.Type, d query.Decimal) (*big.Rat, error) {
	r, ok := new(big.Rat).SetString(string(d))
	if !ok || !d.Valid() {
		return nil, invalidFilter(t, "the filter has a value that is not a decimal number")
	}
	return r, nil
}

func matchDecimal(t entity.Type, f *query.DecimalFilter, v query.Decimal) (bool, error) {
	if f == nil {
		return true, nil
	}
	if f.IsEmpty() {
		return false, invalidFilter(t, "a decimal filter has no operator")
	}
	have, err := ratOf(t, v)
	if err != nil {
		return false, err
	}
	ok := true
	for _, c := range []struct {
		want *query.Decimal
		test func(int) bool
	}{
		{f.Equals, func(c int) bool { return c == 0 }},
		{f.NotEquals, func(c int) bool { return c != 0 }},
		{f.GreaterThan, func(c int) bool { return c > 0 }},
		{f.GreaterThanOrEqual, func(c int) bool { return c >= 0 }},
		{f.LessThan, func(c int) bool { return c < 0 }},
		{f.LessThanOrEqual, func(c int) bool { return c <= 0 }},
	} {
		if c.want == nil {
			continue
		}
		want, err := ratOf(t, *c.want)
		if err != nil {
			return false, err
		}
		ok = ok && c.test(have.Cmp(want))
	}
	return ok, nil
}

// matchTime applies a time filter to a column that may be NULL: a NULL matches no operator.
func matchTime(t entity.Type, f *query.TimeFilter, v *time.Time) (bool, error) {
	if f == nil {
		return true, nil
	}
	if *f == (query.TimeFilter{}) {
		return false, invalidFilter(t, "a time filter has no operator")
	}
	if v == nil {
		return false, nil
	}
	ok := true
	if f.Before != nil {
		ok = ok && v.Before(*f.Before)
	}
	if f.After != nil {
		ok = ok && v.After(*f.After)
	}
	if f.Equals != nil {
		ok = ok && v.Equal(*f.Equals)
	}
	if f.NotEquals != nil {
		ok = ok && !v.Equal(*f.NotEquals)
	}
	return ok, nil
}

// compare orders two fair shares by the keys of an order. A NULL created_at is last in both
// directions. The target is the last key, in the direction of the last order key.
func compare(order []query.Order[OrderField], a, b attrs) int {
	dir := query.Desc
	for _, o := range order {
		dir = o.Direction
		var c int
		switch o.Field {
		case OrderFairShareFactor:
			ra, errA := ratOf(a.t, a.factor)
			rb, errB := ratOf(a.t, b.factor)
			if errA == nil && errB == nil {
				c = ra.Cmp(rb)
			}
		case OrderCreatedAt:
			switch {
			case a.createdAt == nil && b.createdAt == nil:
			case a.createdAt == nil:
				return 1
			case b.createdAt == nil:
				return -1
			default:
				c = a.createdAt.Compare(*b.createdAt)
			}
		}
		if c != 0 {
			if o.Direction == query.Desc {
				c = -c
			}
			return c
		}
	}
	c := bytes.Compare(a.key, b.key)
	if dir == query.Desc {
		c = -c
	}
	return c
}

// Select filters, orders and pages the fair shares of the targets a scoped search read, as the
// search of the rows does: the default order is created_at descending, a page is at most
// MaxLimit rows and Total counts the rows that match.
func Select[T any](items []T, attrsOf func(T) attrs, in SearchInput) (query.Result[T], error) {
	t := entity.Type("")
	if len(items) > 0 {
		t = attrsOf(items[0]).t
	}
	if err := in.Page.Validate(); err != nil {
		return query.Result[T]{}, invalidFilter(t, err.Error())
	}
	limit, offset := in.Page.EffectiveLimit(), in.Page.EffectiveOffset()
	if limit > MaxLimit {
		return query.Result[T]{}, invalidFilter(t, "the limit is over the maximum 100")
	}
	if in.Order != nil && len(in.Order) == 0 {
		return query.Result[T]{}, invalidFilter(t, "order must not be empty")
	}
	order := in.Order
	if order == nil {
		order = []query.Order[OrderField]{{Field: OrderCreatedAt, Direction: query.Desc}}
	}
	seen := map[OrderField]bool{OrderFairShareFactor: false, OrderCreatedAt: false}
	for _, o := range order {
		if seen[o.Field] {
			return query.Result[T]{}, invalidFilter(t, "an order field is named twice")
		}
		seen[o.Field] = true
	}
	var kept []T
	for _, it := range items {
		if in.Filter.IsZero() {
			kept = append(kept, it)
			continue
		}
		ok, err := in.Filter.matches(attrsOf(it))
		if err != nil {
			return query.Result[T]{}, err
		}
		if ok {
			kept = append(kept, it)
		}
	}
	slices.SortStableFunc(kept, func(x, y T) int { return compare(order, attrsOf(x), attrsOf(y)) })
	res := query.Result[T]{Total: len(kept), HasPrevious: offset > 0}
	if in.Skip.Total {
		res.Total = 0
	}
	if offset >= len(kept) {
		return res, nil
	}
	end := min(offset+limit, len(kept))
	res.HasNext = end < len(kept)
	if !in.Skip.Items {
		res.Items = kept[offset:end]
	}
	return res, nil
}

// SelectDomains is Select for domain fair shares.
func SelectDomains(items []DomainShare, in SearchInput) (query.Result[DomainShare], error) {
	return Select(items, DomainShare.attrs, in)
}

// SelectProjects is Select for project fair shares.
func SelectProjects(items []ProjectShare, in SearchInput) (query.Result[ProjectShare], error) {
	return Select(items, ProjectShare.attrs, in)
}

// SelectUsers is Select for user fair shares.
func SelectUsers(items []UserShare, in SearchInput) (query.Result[UserShare], error) {
	return Select(items, UserShare.attrs, in)
}
