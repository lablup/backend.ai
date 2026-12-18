package authproviderstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the instances of the whole table (a superadmin or a monitor). It reads
// from the standby when the standby replayed the write positions of the request. A read records
// no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in authprovider.SearchInput) (query.Result[authprovider.Instance], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f authprovider.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond(schema.AuthProvidersID, *f.EntityID, false))
	}
	if f.Slug != nil {
		cs = append(cs, search.Match(schema.AuthProvidersSlug, *f.Slug))
	}
	if f.Kind != nil {
		cs = append(cs, search.Match(schema.AuthProvidersKind, *f.Kind))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.AuthProvidersName, *f.Name))
	}
	if f.Enabled != nil {
		cs = append(cs, search.Eq(schema.AuthProvidersEnabled, *f.Enabled))
	}
	if f.Provisioning != nil {
		cs = append(cs, provisioningCond(*f.Provisioning))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.AuthProvidersCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.AuthProvidersUpdatedAt, *f.UpdatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(allConds(f.And, filterCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(allConds(f.Or, filterCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(allConds(f.Not, filterCond)...)))
	}
	return search.And(cs...)
}

// provisioningCond turns an enum filter on the provisioning column into a condition.
func provisioningCond(f query.EnumFilter[string]) search.Cond {
	anyOf := func(vs []string) []search.Cond {
		out := make([]search.Cond, len(vs))
		for i, v := range vs {
			out[i] = search.Eq(schema.AuthProvidersProvisioning, v)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(schema.AuthProvidersProvisioning, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(schema.AuthProvidersProvisioning, *f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(anyOf(f.NotIn)...)))
	}
	return search.And(cs...)
}
