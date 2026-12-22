package artifactregistrystore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the registries of the whole table (a superadmin or a monitor). It
// reads from the standby when the standby replayed the write positions of the request. A read
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in artifactregistry.SearchInput) (query.Result[artifactregistry.Registry], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f artifactregistry.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRegistriesID, *f.EntityID, false, entity.NewID[entity.ArtifactRegistryKind]))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.ArtifactRegistriesName, *f.Name))
	}
	if f.Type != nil {
		cs = append(cs, search.Match(schema.ArtifactRegistriesType, *f.Type))
	}
	if f.URL != nil {
		cs = append(cs, search.Match(schema.ArtifactRegistriesURL, *f.URL))
	}
	if len(f.Settings) > 0 {
		cs = append(cs, search.SettingsContains(
			search.SettingsColumns{Name: schema.ArtifactRegistriesType, Settings: settingsColumn},
			search.SettingsFilter{Keys: s.exts, Name: typeNameOf(f.Type), Conds: f.Settings},
		))
	}
	if f.CredentialID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRegistriesCredentialID, *f.CredentialID, true, entity.NewID[entity.CredentialKind]))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactRegistriesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactRegistriesUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(artifactregistry.Type(), *f.Labels))
	}
	if f.Artifacts != nil {
		cs = append(cs, artifactRelationCond(*f.Artifacts))
	}
	if f.And != nil {
		cs = append(cs, search.And(s.filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(s.filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(s.filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

// typeNameOf is the entity extension name an equality condition on the type names, nil when
// the filter has none.
func typeNameOf(f *query.StringFilter) *entityext.Name {
	if f == nil || f.Equals == nil {
		return nil
	}
	n, err := entityext.ParseName(*f.Equals)
	if err != nil {
		return nil
	}
	return &n
}

func (s *Store) filterConds(fs []artifactregistry.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the typed id column col into a condition. The not operators
// of a column that may be NULL match its NULL rows too.
func uuidCond[T search.TypedID](col schema.Col[T], f query.UUIDFilter, nullable bool, conv func(uuid.UUID) T) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, conv(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, negate(col, search.Eq(col, conv(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In, conv)...))
	}
	if f.NotIn != nil {
		cs = append(cs, negate(col, search.Or(uuidConds(col, f.NotIn, conv)...), nullable))
	}
	return search.And(cs...)
}

func uuidConds[T search.TypedID](col schema.Col[T], ids []uuid.UUID, conv func(uuid.UUID) T) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, conv(id))
	}
	return out
}

// negate is the not of c on col: a column that may be NULL matches its NULL rows too.
func negate[T any](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// GlobalAggregate computes the registries of the whole table in total and for each group (a
// superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch, so
// the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in artifactregistry.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in artifactregistry.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: artifactregistry.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	groups, err := aggregateGroups(r.in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(r.in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{
		Where:  r.s.filterCond(r.in.Filter),
		Groups: groups,
		Order:  order,
		Limit:  r.in.Limit,
	})
}

func aggregateGroups(in []query.Group[artifactregistry.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group of an artifact registry takes no interval or time zone")
		}
		switch g.Field {
		case artifactregistry.GroupType:
			out[i] = search.TextGroup(schema.ArtifactRegistriesType)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

func aggregateOrder(in artifactregistry.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		switch o.Field {
		case artifactregistry.PartType:
			idx, err := groupKeyIndex(in.GroupBy, artifactregistry.GroupType)
			if err != nil {
				return nil, err
			}
			ao.By, ao.Index = query.ByKey, idx
		case artifactregistry.PartCount:
			ao.By = query.ByCount
		default:
			return nil, invalidSearch("unknown order part")
		}
		out[i] = ao
	}
	return out, nil
}

func groupKeyIndex(groups []query.Group[artifactregistry.GroupField], f artifactregistry.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(artifactregistry.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// SearchReadable searches the registries the acting user may read. A superadmin and a monitor
// read every registry; any other user reads the ones it holds READ on, and none is an empty
// page. A read records no audit entry.
func (s *Store) SearchReadable(ctx context.Context, in artifactregistry.SearchInput) (query.Result[artifactregistry.Registry], error) {
	return pipeline.ReadReadable(ctx, s.std.Pipeline, artifactregistry.SearchReadableOperation(), readableSearch{s: s, in: in})
}

// readableSearch is the read of SearchReadable.
type readableSearch struct {
	s  *Store
	in artifactregistry.SearchInput
}

func (readableSearch) ReadTarget() db.ReadTarget { return db.ReadStandby }

// candidatePage is the number of registries one statement reads when the candidates are listed:
// the page limit of the search.
const candidatePage = search.DefaultMaxLimit

// Candidates are the ids of the registries that match the filter, page by page. The set is the
// registries of the filter, not the page of the answer: the gate decides them all.
func (r readableSearch) Candidates(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	var out []entity.RuntimeID
	limit := candidatePage
	for {
		offset := len(out)
		res, err := r.s.searcher.Global(ctx, tx, search.Query{
			Where: r.s.filterCond(r.in.Filter), Page: query.Page{Limit: &limit, Offset: &offset},
			Columns: registryColumns(), Skip: query.Skip{Total: true},
		})
		if err != nil {
			return nil, db.TranslateError(err, artifactregistry.Type(), errcode.Search)
		}
		for _, v := range res.Items {
			out = append(out, v.ID.Runtime())
		}
		if len(res.Items) < limit {
			return out, nil
		}
	}
}

func (r readableSearch) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (query.Result[artifactregistry.Registry], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[artifactregistry.Registry]{}, err
	}
	if !readable.All {
		// No readable id matches no row, and the search still checks the page.
		ids := make([]entity.ArtifactRegistryID, len(readable.IDs))
		for i, id := range readable.IDs {
			ids[i] = entity.NewID[entity.ArtifactRegistryKind](id.UUID)
		}
		q.Where = search.And(q.Where, search.In(schema.ArtifactRegistriesID, ids))
	}
	return r.s.searcher.Global(ctx, tx, q)
}
