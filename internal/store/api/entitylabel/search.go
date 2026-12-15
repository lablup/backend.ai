package entitylabelstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ScopedSearch reads one page of the labels of the targets, with the total. The gate is the
// READ of every target, and one target that is refused refuses all of them. The global READ of
// the labels passes as well. It reads from the standby when the standby replayed the write
// positions of the user and of the permissions, and records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, in entitylabel.ScopedSearchInput) (query.Result[entitylabel.Label], error) {
	if err := entitylabel.ValidateTargets(in.Targets); err != nil {
		return query.Result[entitylabel.Label]{}, err
	}
	return pipeline.Read(ctx, s.env, scopedRead{s: s, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s  *Store
	in entitylabel.ScopedSearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	owners := make([]rbac.SingleRequirement, len(r.in.Targets))
	for i, t := range r.in.Targets {
		owners[i] = rbac.SingleRequirement{Op: entitylabel.ScopedSearchOperation(), ID: t}
	}
	return rbac.FieldRequirement{Owners: owners, Global: entitylabel.GlobalSearchOperation()}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[entitylabel.Label], error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, r.in.Order)
	if err != nil {
		return query.Result[entitylabel.Label]{}, err
	}
	return r.s.searcher.Global(ctx, tx, search.Query{
		Where:   search.And(ownersCond(r.in.Targets), scopedFilterCond(r.in.Filter)),
		Order:   order,
		Page:    r.in.Page,
		Columns: labelColumns(),
		Skip:    r.in.Skip,
	})
}

// ownersCond is the condition of the labels of any of the targets.
func ownersCond(targets []entity.RuntimeID) search.Cond {
	cs := make([]search.Cond, len(targets))
	for i, t := range targets {
		cs[i] = search.And(search.Eq(schema.EntityLabelsEntityType, string(t.Type)), search.Eq(schema.EntityLabelsEntityID, t.UUID))
	}
	return search.Or(cs...)
}

// scopedFilterCond turns a filter into a condition: the conditions that are set apply together
// to one label.
func scopedFilterCond(f entitylabel.ScopedFilter) search.Cond {
	cs := []search.Cond{search.LabelFilter(f.EntityLabelFilter)}
	if f.And != nil {
		cs = append(cs, search.And(scopedFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(scopedFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(scopedFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func scopedFilterConds(fs []entitylabel.ScopedFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = scopedFilterCond(f)
	}
	return out
}
