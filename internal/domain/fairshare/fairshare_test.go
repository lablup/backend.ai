package fairshare_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestValidateWeight(t *testing.T) {
	d := func(s string) *query.Decimal { v := query.Decimal(s); return &v }
	for name, tc := range map[string]struct {
		w  *query.Decimal
		ok bool
	}{
		"nil uses the profile":    {nil, true},
		"positive":                {d("1.5"), true},
		"zero":                    {d("0"), false},
		"negative":                {d("-1"), false},
		"not a number":            {d("x"), false},
		"too many integer digits": {d("1234567"), false},
	} {
		t.Run(name, func(t *testing.T) {
			err := fairshare.ValidateWeight(fairshare.DomainShareType(), tc.w)
			assert.Equal(t, tc.ok, err == nil)
		})
	}
}

func TestBulkValidate(t *testing.T) {
	rg := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	a := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	assert.Error(t, fairshare.BulkUpsertDomainWeights{ResourceGroupID: rg}.Validate())
	assert.Error(t, fairshare.BulkUpsertDomainWeights{ResourceGroupID: rg, Items: []fairshare.DomainWeightItem{{DomainID: a}, {DomainID: a}}}.Validate())
	assert.NoError(t, fairshare.BulkUpsertDomainWeights{ResourceGroupID: rg, Items: []fairshare.DomainWeightItem{{DomainID: a}}}.Validate())
}

func domainShare(id entity.DomainID, factor query.Decimal) fairshare.DomainShare {
	s := fairshare.DomainShare{DomainID: id}
	s.Snapshot = fairshare.DefaultSnapshot()
	s.Snapshot.FairShareFactor = factor
	return s
}

func TestSelectDomains(t *testing.T) {
	a := entity.NewID[entity.DomainKind](uuid.MustParse("00000000-0000-0000-0000-000000000001"))
	b := entity.NewID[entity.DomainKind](uuid.MustParse("00000000-0000-0000-0000-000000000002"))
	c := entity.NewID[entity.DomainKind](uuid.MustParse("00000000-0000-0000-0000-000000000003"))
	items := []fairshare.DomainShare{domainShare(a, "0.5"), domainShare(b, "1"), domainShare(c, "0.25")}

	t.Run("orders by the factor", func(t *testing.T) {
		res, err := fairshare.SelectDomains(items, fairshare.SearchInput{
			Order: []query.Order[fairshare.OrderField]{{Field: fairshare.OrderFairShareFactor, Direction: query.Desc}},
		})
		require.NoError(t, err)
		assert.Equal(t, 3, res.Total)
		assert.Equal(t, []entity.DomainID{b, a, c}, []entity.DomainID{res.Items[0].DomainID, res.Items[1].DomainID, res.Items[2].DomainID})
	})
	t.Run("filters and pages", func(t *testing.T) {
		half := query.Decimal("0.5")
		limit := 1
		res, err := fairshare.SelectDomains(items, fairshare.SearchInput{
			Filter: fairshare.Filter{FairShareFactor: &query.DecimalFilter{GreaterThanOrEqual: &half}},
			Page:   query.Page{Limit: &limit},
		})
		require.NoError(t, err)
		assert.Equal(t, 2, res.Total)
		assert.Len(t, res.Items, 1)
		assert.True(t, res.HasNext)
	})
	t.Run("an empty filter is invalid", func(t *testing.T) {
		_, err := fairshare.SelectDomains(items, fairshare.SearchInput{Filter: fairshare.Filter{And: []fairshare.Filter{{}}}})
		assert.Error(t, err)
	})
	t.Run("a limit over the maximum is invalid", func(t *testing.T) {
		limit := fairshare.MaxLimit + 1
		_, err := fairshare.SelectDomains(items, fairshare.SearchInput{Page: query.Page{Limit: &limit}})
		assert.Error(t, err)
	})
}

func TestCalculateIsDeterministic(t *testing.T) {
	today := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	d1, d2 := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	p := uuid.Must(uuid.NewV7())
	u1, u2 := fairshare.UserProject{User: uuid.Must(uuid.NewV7()), Project: p}, fairshare.UserProject{User: uuid.Must(uuid.NewV7()), Project: p}
	usage := func(v float64) []fairshare.DailyUsage {
		return []fairshare.DailyUsage{{Date: today, Slots: map[string]float64{"cpu": v}}, {Date: today.AddDate(0, 0, -3), Slots: map[string]float64{"cpu": v}}}
	}
	in := fairshare.CalcInput{
		Today: today, HalfLifeDays: 7, LookbackDays: 28, DefaultWeight: 1,
		Capacity:      map[string]float64{"cpu": 100},
		Domains:       map[uuid.UUID]fairshare.Target{d1: {Usage: usage(1e6)}, d2: {Usage: usage(10)}},
		Projects:      map[uuid.UUID]fairshare.Target{p: {}},
		Users:         map[fairshare.UserProject]fairshare.Target{u1: {Usage: usage(5e6)}, u2: {Usage: usage(1)}},
		ProjectDomain: map[uuid.UUID]uuid.UUID{p: d1},
	}
	first := fairshare.Calculate(in)
	for range 20 {
		assert.Equal(t, first, fairshare.Calculate(in))
	}
	assert.Greater(t, first.Domains[d2].FairShareFactor, first.Domains[d1].FairShareFactor)
	assert.InDelta(t, 1, first.Projects[p].FairShareFactor, 0)
	assert.Less(t, first.Ranks[u2], first.Ranks[u1])
	assert.Equal(t, today.AddDate(0, 0, -27), first.LookbackStart)
}
