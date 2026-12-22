package datasourcestore

import (
	"bytes"
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/datasource/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Link makes the agent send the signal of the data source there, in place of the data source it
// had for that signal. A linked pair stays. An agent or a data source that does not exist is
// not found. The gate is the UPDATE of both ends, which a superadmin holds.
func (s *Store) Link(ctx context.Context, p datasource.AgentPair) (datasource.AgentLink, error) {
	return pipeline.Write(ctx, s.env, linkWrite{s: s, pair: p, link: true})
}

// Unlink removes the link, so the agent uses the default data source of the signal. A pair that
// is not linked is not found.
func (s *Store) Unlink(ctx context.Context, p datasource.AgentPair) (datasource.AgentLink, error) {
	return pipeline.Write(ctx, s.env, linkWrite{s: s, pair: p})
}

// AgentLinkResults is the answer of a partial bulk link or unlink.
type AgentLinkResults = query.Partial[datasource.AgentPair, datasource.AgentLink]

// PartialBulkLink links each pair. A pair that fails is in Failed and does not undo the others.
// The pairs are processed in the order of the agent id and then the data source id, so that
// two requests take their locks in the same order, and answered in the order given.
func (s *Store) PartialBulkLink(ctx context.Context, pairs []datasource.AgentPair) (AgentLinkResults, error) {
	return s.bulkLink(ctx, bulkLinkWrite{s: s, pairs: pairs, link: true})
}

// PartialBulkUnlink unlinks each pair.
func (s *Store) PartialBulkUnlink(ctx context.Context, pairs []datasource.AgentPair) (AgentLinkResults, error) {
	return s.bulkLink(ctx, bulkLinkWrite{s: s, pairs: pairs})
}

func (s *Store) bulkLink(ctx context.Context, w bulkLinkWrite) (AgentLinkResults, error) {
	if err := datasource.ValidatePairs(errcode.Update, w.pairs); err != nil {
		return AgentLinkResults{}, err
	}
	given := make(map[datasource.AgentPair]int, len(w.pairs))
	for i, p := range w.pairs {
		given[p] = i
	}
	w.pairs = slices.Clone(w.pairs)
	slices.SortFunc(w.pairs, comparePairs)
	res, err := pipeline.WriteBulk(ctx, s.env, w)
	if err != nil {
		return AgentLinkResults{}, err
	}
	slices.SortFunc(res.Successes, func(a, b datasource.AgentLink) int { return given[a.AgentPair] - given[b.AgentPair] })
	slices.SortFunc(res.Failed, func(a, b query.Failure[datasource.AgentPair]) int { return given[a.ID] - given[b.ID] })
	return res, nil
}

func comparePairs(a, b datasource.AgentPair) int {
	x, y := a.AgentID.UUID(), b.AgentID.UUID()
	if c := bytes.Compare(x[:], y[:]); c != 0 {
		return c
	}
	x, y = a.DataSourceID.UUID(), b.DataSourceID.UUID()
	return bytes.Compare(x[:], y[:])
}

// SearchAgents searches the links of the whole table (a superadmin or a monitor).
func (s *Store) SearchAgents(ctx context.Context, in datasource.AgentSearchInput) (query.Result[datasource.AgentLink], error) {
	return standard.GlobalSearch(ctx, s.std, s.links, in)
}

// ListAgents reads one page of the links under each data source of in. A data source the
// acting user cannot read is in Failed.
func (s *Store) ListAgents(ctx context.Context, in datasource.AgentListInput) (query.Partial[datasourceentity.DataSourceID, datasource.AgentList], error) {
	return pipeline.ReadNested(ctx, s.env, sourceLinksRead{s: s, in: in})
}

// ListByAgents reads the links of each agent, only those of data sources the acting user may
// read. An agent the acting user cannot read is in Failed.
func (s *Store) ListByAgents(ctx context.Context, agents []entity.AgentID) (query.Partial[entity.AgentID, datasource.AgentLinks], error) {
	return pipeline.ReadNested(ctx, s.env, agentLinksRead{s: s, agents: agents})
}

type linkWrite struct {
	s    *Store
	pair datasource.AgentPair
	link bool
}

func (w linkWrite) Requirement() rbac.Requirement {
	op := datasource.UnlinkOperation()
	if w.link {
		op = datasource.LinkOperation()
	}
	return rbac.RelationRequirement{Op: op, Ends: w.pair.Ends()}
}

func (w linkWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (datasource.AgentLink, error) {
	return w.s.apply(ctx, tx, linkChange{pair: w.pair, link: w.link})
}

type bulkLinkWrite struct {
	s     *Store
	pairs []datasource.AgentPair
	link  bool
}

func (w bulkLinkWrite) Requirement() rbac.BulkRequirement {
	op := datasource.PartialBulkUnlinkOperation()
	if w.link {
		op = datasource.PartialBulkLinkOperation()
	}
	return rbac.BulkRequirement{Op: op, Kind: rbac.BulkRelations}
}

func (w bulkLinkWrite) Items() []datasource.AgentPair { return w.pairs }

func (bulkLinkWrite) Targets(p datasource.AgentPair) []entity.RuntimeID { return p.Ends() }

func (w bulkLinkWrite) Write(ctx context.Context, tx pgx.Tx, p datasource.AgentPair) (datasource.AgentLink, error) {
	return w.s.apply(ctx, tx, linkChange{pair: p, link: w.link})
}

type linkChange struct {
	pair datasource.AgentPair
	link bool
}

// apply links or unlinks one pair in the transaction.
func (s *Store) apply(ctx context.Context, tx pgx.Tx, c linkChange) (datasource.AgentLink, error) {
	op, p := errcode.Update, c.pair
	out := datasource.AgentLink{AgentPair: p}
	// The changes of the links of one agent run one at a time: the order of the pairs does not
	// give the order of their rows, which are keyed by the signal.
	if err := s.q.LockDataSourceLinks(ctx, tx, "agent_data_sources:"+p.AgentID.UUID().String()); err != nil {
		return out, translate(err, op)
	}
	if !c.link {
		signal, found, err := db.Optional(s.q.DeleteAgentDataSource(ctx, tx, sqlgen.DeleteAgentDataSourceParams{AgentID: p.AgentID, DataSourceID: p.DataSourceID}))
		if err != nil {
			return out, translate(err, op)
		}
		if !found {
			return out, errcode.NewEntity(datasource.Type(), op, errcode.NotFound).WithMsg("the agent is not linked to the data source")
		}
		out.Signal = datasource.Signal(signal)
		return out, nil
	}
	signal, found, err := db.Optional(s.q.ShareDataSourceSignal(ctx, tx, p.DataSourceID))
	if err != nil {
		return out, translate(err, op)
	}
	if !found {
		return out, errcode.NewEntity(datasource.Type(), op, errcode.NotFound).WithMsg("the data source does not exist")
	}
	_, exists, err := db.Optional(s.q.ShareDataSourceAgent(ctx, tx, p.AgentID))
	if err != nil {
		return out, translate(err, op)
	}
	if !exists {
		return out, errcode.NewEntity(entity.AgentKind{}.Type(), op, errcode.NotFound).WithMsg("the agent does not exist")
	}
	if _, err := s.q.SetAgentDataSource(ctx, tx, sqlgen.SetAgentDataSourceParams{AgentID: p.AgentID, Signal: signal, DataSourceID: p.DataSourceID}); err != nil {
		return out, translate(err, op)
	}
	out.Signal = datasource.Signal(signal)
	return out, nil
}

// linkRows is the agent_data_sources table as the search and the lists see it.
type linkRows struct {
	s        *Store
	searcher *search.Searcher[datasource.AgentLink]
}

func newLinkRows(s *Store) (linkRows, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.AgentDataSources,
		Entity: datasource.Type(),
		Key:    []schema.AnyCol{schema.AgentDataSourcesAgentID, schema.AgentDataSourcesSignal},
	})
	if err != nil {
		return linkRows{}, err
	}
	return linkRows{s: s, searcher: search.New(spec, linkScanner{})}, nil
}

func linkColumns() []schema.AnyCol {
	return []schema.AnyCol{schema.AgentDataSourcesAgentID, schema.AgentDataSourcesSignal, schema.AgentDataSourcesDataSourceID}
}

type linkScanner struct{}

func (linkScanner) Scan(r search.Row) (datasource.AgentLink, error) {
	var v datasource.AgentLink
	var signal string
	if err := r.Scan(&v.AgentID, &signal, &v.DataSourceID); err != nil {
		return datasource.AgentLink{}, err
	}
	v.Signal = datasource.Signal(signal)
	return v, nil
}

func (linkRows) SearchOp() rbac.GlobalOp { return datasource.SearchAgentsOperation() }

func (r linkRows) Searcher() *search.Searcher[datasource.AgentLink] { return r.searcher }

func (linkRows) SearchQuery(in datasource.AgentSearchInput) (search.Query, error) {
	return search.Query{Where: linkFilterCond(in.Filter), Page: in.Page, Columns: linkColumns(), Skip: in.Skip}, nil
}

// sourceLinksRead is the read of ListAgents.
type sourceLinksRead struct {
	s  *Store
	in datasource.AgentListInput
}

func (sourceLinksRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: datasource.ListAgentsOperation()}
}

func (sourceLinksRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r sourceLinksRead) Parents() []datasourceentity.DataSourceID { return r.in.DataSources }

func (r sourceLinksRead) Targets(ctx context.Context, tx pgx.Tx, parents []datasourceentity.DataSourceID) ([]entity.RuntimeID, error) {
	found, err := r.s.q.ListDataSourceAgentTargets(ctx, tx, uuids(parents))
	if err != nil {
		return nil, translate(err, errcode.Search)
	}
	out := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r sourceLinksRead) Read(ctx context.Context, tx pgx.Tx, parents []datasourceentity.DataSourceID, readable pipeline.Readable) ([]datasource.AgentList, error) {
	var where search.Cond
	if !readable.All {
		ids, err := idsOf[entity.AgentKind](readable.IDs)
		if err != nil {
			return nil, err
		}
		where = search.In(schema.AgentDataSourcesAgentID, ids)
	}
	pages, err := search.Partitioned(ctx, r.s.links.searcher, tx, search.Partition[datasource.AgentLink, datasourceentity.DataSourceID]{
		Parents:   parents,
		Column:    schema.AgentDataSourcesDataSourceID,
		Query:     search.Query{Where: where, Page: r.in.Page, Columns: linkColumns(), Skip: r.in.Skip},
		ParentKey: bySource{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]datasource.AgentList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[datasource.AgentLink]{Items: []datasource.AgentLink{}}
		}
		out[i] = datasource.AgentList{DataSourceID: p, Page: page}
	}
	return out, nil
}

// agentLinksRead is the read of ListByAgents.
type agentLinksRead struct {
	s      *Store
	agents []entity.AgentID
}

func (agentLinksRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: datasource.ListAgentsOperation()}
}

func (agentLinksRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r agentLinksRead) Parents() []entity.AgentID { return r.agents }

func (r agentLinksRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.AgentID) ([]entity.RuntimeID, error) {
	found, err := r.s.q.ListAgentDataSourceTargets(ctx, tx, uuids(parents))
	if err != nil {
		return nil, translate(err, errcode.Search)
	}
	out := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r agentLinksRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.AgentID, readable pipeline.Readable) ([]datasource.AgentLinks, error) {
	var where search.Cond
	if !readable.All {
		ids, err := idsOf[datasourceentity.Kind](readable.IDs)
		if err != nil {
			return nil, err
		}
		where = search.In(schema.AgentDataSourcesDataSourceID, ids)
	}
	// An agent has one link for each signal at most, so the default page holds all of them.
	pages, err := search.Partitioned(ctx, r.s.links.searcher, tx, search.Partition[datasource.AgentLink, entity.AgentID]{
		Parents:   parents,
		Column:    schema.AgentDataSourcesAgentID,
		Query:     search.Query{Where: where, Columns: linkColumns(), Skip: query.Skip{Total: true}},
		ParentKey: byAgent{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]datasource.AgentLinks, len(parents))
	for i, p := range parents {
		out[i] = datasource.AgentLinks{AgentID: p, Links: append([]datasource.AgentLink{}, pages[p].Items...)}
	}
	return out, nil
}

func idsOf[K entity.Kind](list []entity.RuntimeID) ([]entity.ID[K], error) {
	out := make([]entity.ID[K], 0, len(list))
	for _, rt := range list {
		id, err := entity.As[K](rt)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

type bySource struct{}

func (bySource) ParentOf(l datasource.AgentLink) datasourceentity.DataSourceID { return l.DataSourceID }

type byAgent struct{}

func (byAgent) ParentOf(l datasource.AgentLink) entity.AgentID { return l.AgentID }
