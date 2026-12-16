package bootstrapscriptstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ScopedSearch reads the scripts of users. The caller needs the READ of every user, or the
// global read of the scripts. A read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, users []entity.UserID, in bootstrapscript.SearchInput) (query.Result[bootstrapscript.Script], error) {
	return pipeline.Read(ctx, s.env, scopedRead{s: s, users: users, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s     *Store
	users []entity.UserID
	in    bootstrapscript.SearchInput
}

func (r scopedRead) ids() []entity.RuntimeID {
	out := make([]entity.RuntimeID, len(r.users))
	for i, u := range r.users {
		out[i] = u.Runtime()
	}
	return out
}

func (r scopedRead) Requirement() rbac.Requirement {
	owners := make([]rbac.SingleRequirement, len(r.users))
	for i, u := range r.users {
		owners[i] = rbac.SingleRequirement{Op: bootstrapscript.ScopedSearchOperation(), ID: u.Runtime()}
	}
	return rbac.FieldRequirement{Owners: owners, Global: bootstrapscript.SearchOperation()}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[bootstrapscript.Script], error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, r.in.Order)
	if err != nil {
		return query.Result[bootstrapscript.Script]{}, err
	}
	q := search.Query{Where: filterCond(r.in.Filter), Order: order, Page: r.in.Page, Columns: scriptColumns(), Skip: r.in.Skip}
	res, err := r.s.searcher.Scoped(ctx, tx, r.ids(), q)
	if err != nil {
		return res, err
	}
	return res, r.s.fill(ctx, tx, res.Items)
}

// SearchRevisions reads the revisions of one script. The gate is the UPDATE of its owner user.
// A read records no audit entry.
func (s *Store) SearchRevisions(ctx context.Context, id entity.BootstrapScriptID, in bootstrapscript.RevisionSearchInput) (query.Result[bootstrapscript.Revision], error) {
	return pipeline.Read(ctx, s.env, revisionsRead{s: s, id: id, in: in})
}

// revisionsRead is the read of SearchRevisions.
type revisionsRead struct {
	s  *Store
	id entity.BootstrapScriptID
	in bootstrapscript.RevisionSearchInput
}

func (revisionsRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: bootstrapscript.SearchRevisionsOperation()}
}

func (r revisionsRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return r.s.ownerOf(ctx, tx, r.id, bootstrapscript.SearchRevisionsOperation().CodeOperation)
}

func (revisionsRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r revisionsRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[bootstrapscript.Revision], error) {
	order, err := search.Resolve(r.s.revSpec, r.s.revisionSort, r.in.Order)
	if err != nil {
		return query.Result[bootstrapscript.Revision]{}, err
	}
	q := search.Query{Where: revisionCond(r.in.Filter), Order: order, Page: r.in.Page, Columns: revisionColumns(), Skip: r.in.Skip}
	return r.s.revSearcher.Scoped(ctx, tx, []entity.RuntimeID{{Type: bootstrapscript.Type(), UUID: r.id.UUID()}}, q)
}

// BulkGetRevisions reads each revision of ids. One whose script's owner the acting user may not
// update, or that does not exist, is in Failed. A read records no audit entry.
func (s *Store) BulkGetRevisions(ctx context.Context, ids []entity.BootstrapScriptRevisionID) (query.Partial[entity.BootstrapScriptRevisionID, bootstrapscript.Revision], error) {
	return pipeline.ReadBulk(ctx, s.env, bulkRevisionsRead{s: s, ids: ids})
}

// bulkRevisionsRead is the bulk read of BulkGetRevisions. The owner of a revision is the user of its script.
type bulkRevisionsRead struct {
	s   *Store
	ids []entity.BootstrapScriptRevisionID
}

func (bulkRevisionsRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: bootstrapscript.BulkGetRevisionsOperation(), Kind: rbac.BulkFieldOwners}
}

func (bulkRevisionsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkRevisionsRead) Items() []entity.BootstrapScriptRevisionID { return r.ids }

// Targets is not called: the owners are read by FieldOwners.
func (bulkRevisionsRead) Targets(entity.BootstrapScriptRevisionID) []entity.RuntimeID { return nil }

func (r bulkRevisionsRead) FieldOwners(ctx context.Context, tx pgx.Tx, ids []entity.BootstrapScriptRevisionID) ([]entity.RuntimeID, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := r.s.q.ListBootstrapScriptRevisionOwners(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, bootstrapscript.Type(), errcode.Read)
	}
	byID := make(map[uuid.UUID]entity.UserID, len(rows))
	for _, row := range rows {
		byID[row.ID] = row.UserID
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		if u, ok := byID[id.UUID()]; ok {
			out[i] = u.Runtime()
		}
	}
	return out, nil
}

func (r bulkRevisionsRead) Read(ctx context.Context, tx pgx.Tx, id entity.BootstrapScriptRevisionID) (bootstrapscript.Revision, error) {
	got, err := r.s.q.GetBootstrapScriptRevision(ctx, tx, id.UUID())
	if err != nil {
		return bootstrapscript.Revision{}, db.TranslateError(err, bootstrapscript.Type(), errcode.Read)
	}
	return revisionOf(got), nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f bootstrapscript.Filter) search.Cond {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, uuidCond(*f.FieldID))
	}
	if f.IsDefault != nil {
		isDefault := search.Exists(schema.UserDefaultBootstrapScriptsScriptID, search.Cond{})
		if !*f.IsDefault {
			isDefault = search.Not(isDefault)
		}
		cs = append(cs, isDefault)
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.BootstrapScriptsCreatedAt, *f.CreatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []bootstrapscript.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

func revisionCond(f bootstrapscript.RevisionFilter) search.Cond {
	var cs []search.Cond
	if f.RevisionNumber != nil {
		cs = append(cs, search.Int(schema.BootstrapScriptRevisionsRevisionNumber, *f.RevisionNumber))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.BootstrapScriptRevisionsCreatedAt, *f.CreatedAt))
	}
	return search.And(cs...)
}

// uuidCond turns a UUID filter on the id column into a condition.
func uuidCond(f query.UUIDFilter) search.Cond {
	one := func(id uuid.UUID) search.Cond { return search.Eq(schema.BootstrapScriptsID, id) }
	many := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = one(id)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, one(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(one(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(many(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(many(f.NotIn)...)))
	}
	return search.And(cs...)
}
