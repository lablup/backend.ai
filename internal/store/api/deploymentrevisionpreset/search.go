package deploymentrevisionpresetstore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in deploymentrevisionpreset.SearchInput) (query.Result[deploymentrevisionpreset.Preset], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// PublicSearch searches the whole table for an account that may read in the public scope.
func (s *Store) PublicSearch(ctx context.Context, in deploymentrevisionpreset.SearchInput) (query.Result[deploymentrevisionpreset.Preset], error) {
	return pipeline.Read(ctx, s.std.Pipeline, publicSearchRead{s: s, in: in})
}

type publicSearchRead struct {
	s  *Store
	in deploymentrevisionpreset.SearchInput
}

func (r publicSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: deploymentrevisionpreset.PublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

func (publicSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[deploymentrevisionpreset.Preset], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[deploymentrevisionpreset.Preset]{}, err
	}
	return r.s.searchFilled(ctx, tx, q)
}

// searchFilled runs a global search and fills the slots and the values of the page.
func (s *Store) searchFilled(ctx context.Context, tx pgx.Tx, q search.Query) (query.Result[deploymentrevisionpreset.Preset], error) {
	res, err := s.searcher.Global(ctx, tx, q)
	if err != nil {
		return res, err
	}
	if len(res.Items) > 0 {
		if err := s.fill(ctx, tx, res.Items); err != nil {
			return query.Result[deploymentrevisionpreset.Preset]{}, err
		}
	}
	return res, nil
}

// AvailableSearch searches the presets whose slots meet every least quantity of a model card.
// The caller needs the READ in the public scope and the READ of the model card. A model card
// with no requirement fits every preset. With no order the presets come by rank ascending.
func (s *Store) AvailableSearch(ctx context.Context, card entity.ModelCardID, in deploymentrevisionpreset.SearchInput) (query.Result[deploymentrevisionpreset.Preset], error) {
	return pipeline.Read(ctx, s.std.Pipeline, availableRead{s: s, card: card, in: in})
}

type availableRead struct {
	s    *Store
	card entity.ModelCardID
	in   deploymentrevisionpreset.SearchInput
}

func (r availableRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: deploymentrevisionpreset.AvailableSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

// References are the READ of the model card the presets are searched for.
func (r availableRead) References() []rbac.Requirement {
	return []rbac.Requirement{rbac.SingleRequirement{
		Op: deploymentrevisionpreset.ModelCardReadOperation(entity.ModelCardKind{}.Type()), ID: r.card.Runtime(),
	}}
}

func (availableRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r availableRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[deploymentrevisionpreset.Preset], error) {
	var zero query.Result[deploymentrevisionpreset.Preset]
	in := r.in
	if len(in.Order) == 0 {
		in.Order = []query.Order[deploymentrevisionpreset.OrderField]{{Field: deploymentrevisionpreset.OrderRank, Direction: query.Asc}}
	}
	q, err := r.s.searchQuery(in)
	if err != nil {
		return zero, err
	}
	asked, err := r.s.q.CountModelCardRequirements(ctx, tx, r.card)
	if err != nil {
		return zero, db.TranslateError(err, deploymentrevisionpreset.Type(), errcode.Search)
	}
	if asked > 0 {
		fits, err := r.s.q.ListPresetsFittingModelCard(ctx, tx, r.card)
		if err != nil {
			return zero, db.TranslateError(err, deploymentrevisionpreset.Type(), errcode.Search)
		}
		q.Where = search.And(q.Where, search.In(schema.DeploymentRevisionPresetsID, fits))
	}
	return r.s.searchFilled(ctx, tx, q)
}

func (s *Store) searchQuery(in deploymentrevisionpreset.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f deploymentrevisionpreset.Filter) search.Cond {
	var cs []search.Cond
	add := func(c search.Cond) { cs = append(cs, c) }
	if f.EntityID != nil {
		add(uuidCond(schema.DeploymentRevisionPresetsID, *f.EntityID))
	}
	if f.RuntimeVariantID != nil {
		add(uuidCond(schema.DeploymentRevisionPresetsRuntimeVariantID, *f.RuntimeVariantID))
	}
	if f.ImageID != nil {
		add(uuidCond(schema.DeploymentRevisionPresetsImageID, *f.ImageID))
	}
	if f.Name != nil {
		add(search.Match(schema.DeploymentRevisionPresetsName, *f.Name))
	}
	if f.Description != nil {
		add(search.MatchNullable(schema.DeploymentRevisionPresetsDescription, *f.Description))
	}
	if f.Strategy != nil {
		add(search.Match(schema.DeploymentRevisionPresetsStrategy, *f.Strategy))
	}
	if f.ReplicaCount != nil {
		add(search.Int(schema.DeploymentRevisionPresetsReplicaCount, *f.ReplicaCount))
	}
	if f.OpenToPublic != nil {
		add(search.Eq(schema.DeploymentRevisionPresetsOpenToPublic, *f.OpenToPublic))
	}
	if f.CreatedAt != nil {
		add(search.Time(schema.DeploymentRevisionPresetsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		add(search.Time(schema.DeploymentRevisionPresetsUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		add(search.Labels(deploymentrevisionpreset.Type(), *f.Labels))
	}
	if f.And != nil {
		add(search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		add(search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		add(search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []deploymentrevisionpreset.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on a typed id column into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	wrap := entity.NewID[K]
	anyOf := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = search.Eq(col, wrap(id))
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, wrap(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, wrap(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(anyOf(f.NotIn)...)))
	}
	return search.And(cs...)
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DeploymentRevisionPresetsID, schema.DeploymentRevisionPresetsRuntimeVariantID, schema.DeploymentRevisionPresetsName,
		schema.DeploymentRevisionPresetsDescription, schema.DeploymentRevisionPresetsRank, schema.DeploymentRevisionPresetsImageID,
		schema.DeploymentRevisionPresetsClusterMode, schema.DeploymentRevisionPresetsClusterSize, schema.DeploymentRevisionPresetsResourceOpts,
		schema.DeploymentRevisionPresetsStartupCommand, schema.DeploymentRevisionPresetsBootstrapScript, schema.DeploymentRevisionPresetsEnviron,
		schema.DeploymentRevisionPresetsModelDefinition, schema.DeploymentRevisionPresetsOpenToPublic, schema.DeploymentRevisionPresetsReplicaCount,
		schema.DeploymentRevisionPresetsRevisionHistoryLimit, schema.DeploymentRevisionPresetsStrategy, schema.DeploymentRevisionPresetsStrategySettings,
		schema.DeploymentRevisionPresetsCreatedAt, schema.DeploymentRevisionPresetsUpdatedAt,
	}
}

// scanner reads a row of deployment_revision_presets.
type scanner struct{}

func (scanner) Scan(r search.Row) (deploymentrevisionpreset.Preset, error) {
	var v deploymentrevisionpreset.Preset
	var mode string
	var created, updated time.Time
	if err := r.Scan(
		&v.ID, &v.RuntimeVariantID, &v.Name, &v.Description, &v.Rank, &v.ImageID, &mode, &v.ClusterSize, &v.ResourceOpts,
		&v.StartupCommand, &v.BootstrapScript, &v.Environ, &v.ModelDefinition, &v.Defaults.OpenToPublic, &v.Defaults.ReplicaCount,
		&v.Defaults.RevisionHistoryLimit, &v.Defaults.Strategy, &v.Defaults.StrategySettings, &created, &updated,
	); err != nil {
		return deploymentrevisionpreset.Preset{}, err
	}
	v.ClusterMode = deploymentrevisionpreset.ClusterMode(mode)
	v.CreatedAt, v.UpdatedAt = created, updated
	return v, nil
}
