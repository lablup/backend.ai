package resourcegroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the resource groups of the whole table (superadmin). It reads from
// the standby when the standby replayed the write positions of the request (BEP-1094). A
// read records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// readableRelated limits the rows a relation filter reads to the ones the acting user may read.
// The zero value limits nothing.
type readableRelated struct {
	limited     bool
	domains     []entity.DomainID
	projects    []entity.ProjectID
	users       []entity.UserID
	sessions    []entity.SessionID
	deployments []entity.DeploymentID
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f resourcegroup.Filter) search.Cond { return filterCondIn(f, readableRelated{}) }

// filterCondIn is filterCond with the rows of the relation filters limited to those of related.
// A row that is not readable is not a related row: it makes no `some` or
// `exists` match and no `every` or `none` miss.
func filterCondIn(f resourcegroup.Filter, related readableRelated) search.Cond {
	return newFilters(related).Cond(f)
}

// newFilters declares the filter of the resource groups. related limits the rows the relation
// filters see, so a request builds its own declaration.
func newFilters(related readableRelated) search.FilterSpec[resourcegroup.Filter] {
	type F = resourcegroup.Filter
	return search.FilterSpec[F]{
		Fields: []search.Field[F]{
			search.UUIDField(schema.ResourceGroupsID, func(f F) *query.UUIDFilter { return f.EntityID }),
			search.StringField(schema.ResourceGroupsName, func(f F) *query.StringFilter { return f.Name }),
			search.NullableStringField(schema.ResourceGroupsDescription, func(f F) *query.StringFilter { return f.Description }),
			boolField(schema.ResourceGroupsIsActive, func(f F) *bool { return f.IsActive }),
			boolField(schema.ResourceGroupsIsPublic, func(f F) *bool { return f.IsPublic }),
			boolField(schema.ResourceGroupsIsDefault, func(f F) *bool { return f.IsDefault }),
			search.UUIDField(schema.ResourceGroupsSchedulingProfileID, func(f F) *query.UUIDFilter { return f.SchedulingProfileID }),
			// The session profile may be NULL: a not operator keeps the NULL rows.
			func(f F) search.Cond {
				if f.SessionProfileID == nil {
					return search.Cond{}
				}
				return sessionUUIDCond(schema.ResourceGroupsSessionProfileID, *f.SessionProfileID, true)
			},
			search.TimeField(schema.ResourceGroupsCreatedAt, func(f F) *query.TimeFilter { return f.CreatedAt }),
			search.LabelsField(resourcegroup.Type(), func(f F) *query.EntityLabelRelationFilter { return f.Labels }),
			func(f F) search.Cond {
				if f.Domains == nil {
					return search.Cond{}
				}
				return scopeRelationIn(domainRelationTable(), related.limited, related.domains).Cond(*f.Domains)
			},
			func(f F) search.Cond {
				if f.Projects == nil {
					return search.Cond{}
				}
				return scopeRelationIn(projectRelationTable(), related.limited, related.projects).Cond(*f.Projects)
			},
			func(f F) search.Cond {
				if f.Users == nil {
					return search.Cond{}
				}
				return scopeRelationIn(userRelationTable(), related.limited, related.users).Cond(*f.Users)
			},
			func(f F) search.Cond {
				if f.Sessions == nil {
					return search.Cond{}
				}
				link := search.Link{Child: schema.SessionsResourceGroupID, Parent: schema.ResourceGroupsID, ID: schema.SessionsID}
				if related.limited {
					link.Where = search.In(schema.SessionsID, related.sessions)
				}
				return search.NewRelation(sessionRelationCond, link).Cond(*f.Sessions)
			},
			func(f F) search.Cond {
				if f.Deployments == nil {
					return search.Cond{}
				}
				link := search.Link{Child: schema.DeploymentsResourceGroupID, Parent: schema.ResourceGroupsID, ID: schema.DeploymentsID}
				if related.limited {
					link.Where = search.In(schema.DeploymentsID, related.deployments)
				}
				return search.NewRelation(deploymentRelationCond, link).Cond(*f.Deployments)
			},
		},
		Nested: func(f F) search.Nested[F] {
			return search.Nested[F]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// boolField is the field of a bool filter.
func boolField[F any](col schema.Col[bool], get func(F) *bool) search.Field[F] {
	return func(f F) search.Cond {
		v := get(f)
		if v == nil {
			return search.Cond{}
		}
		return search.Eq(col, *v)
	}
}

// GlobalAggregate computes the values of the resource groups of the whole table, in total and
// for each group (the gate of GlobalSearch: a superadmin, a monitor, or a user with the READ of the type in the global scope). The filter is that of
// GlobalSearch, so the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in resourcegroup.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in resourcegroup.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: resourcegroup.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	in := r.in
	groups, err := aggregateGroups(in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{
		Where:  filterCond(in.Filter),
		Groups: groups,
		Order:  order,
		Limit:  in.Limit,
	})
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(resourcegroup.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

func aggregateGroups(in []query.Group[resourcegroup.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group takes no interval or time zone")
		}
		switch g.Field {
		case resourcegroup.GroupSchedulingProfile:
			out[i] = search.IDGroup(schema.ResourceGroupsSchedulingProfileID)
		case resourcegroup.GroupIsActive:
			out[i] = search.BoolGroup(schema.ResourceGroupsIsActive)
		case resourcegroup.GroupIsPublic:
			out[i] = search.BoolGroup(schema.ResourceGroupsIsPublic)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in resourcegroup.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		switch o.Field {
		case resourcegroup.PartSchedulingProfile, resourcegroup.PartIsActive, resourcegroup.PartIsPublic:
			ao.By = query.ByKey
			idx, ok := groupIndex(in.GroupBy, partGroup(o.Field))
			if !ok {
				return nil, invalidSearch("an order by a group key needs the field in groupBy")
			}
			ao.Index = idx
		case resourcegroup.PartCount:
			ao.By = query.ByCount
		default:
			return nil, invalidSearch("unknown order part")
		}
		out[i] = ao
	}
	return out, nil
}

func groupIndex(groups []query.Group[resourcegroup.GroupField], f resourcegroup.GroupField) (int, bool) {
	for i, g := range groups {
		if g.Field == f {
			return i, true
		}
	}
	return 0, false
}

// partGroup is the group field an order by a group key refers to.
func partGroup(p resourcegroup.AggregatePart) resourcegroup.GroupField {
	switch p {
	case resourcegroup.PartIsActive:
		return resourcegroup.GroupIsActive
	case resourcegroup.PartIsPublic:
		return resourcegroup.GroupIsPublic
	case resourcegroup.PartSchedulingProfile, resourcegroup.PartCount:
		return resourcegroup.GroupSchedulingProfile
	}
	return resourcegroup.GroupSchedulingProfile
}
