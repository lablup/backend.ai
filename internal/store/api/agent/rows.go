package agentstore

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/agent/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// agentRows is the agents table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Searchable, standard.Filler and standard.Immediate.
type agentRows struct {
	s *Store
}

func (agentRows) Type() entity.Type { return agent.Type() }

func (agentRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               agent.GetOperation(),
		Update:            agent.UpdateOperation(),
		Purge:             agent.PurgeOperation(),
		BulkGet:           agent.BulkGetOperation(),
		PartialBulkUpdate: agent.PartialBulkUpdateOperation(),
		PartialBulkPurge:  agent.PartialBulkPurgeOperation(),
	}
}

func (agentRows) ValidateIDs(op errcode.Operation, ids []entity.AgentID) error {
	return agent.ValidateBulkIDs(op, ids)
}

func (r agentRows) Read(ctx context.Context, tx pgx.Tx, id entity.AgentID, op errcode.Operation) (agent.Agent, error) {
	got, err := r.s.q.GetAgent(ctx, tx, id)
	if err != nil {
		return agent.Agent{}, db.TranslateError(err, agent.Type(), op)
	}
	return r.s.complete(ctx, tx, got, op)
}

// Lock reads the row and holds its lock until the end of the transaction. A purge locks the
// runtime object before the row, the order a report takes, and is refused here when the
// agent still runs or when kernels or replicas still refer to it.
func (r agentRows) Lock(ctx context.Context, tx pgx.Tx, id entity.AgentID, op errcode.Operation) (agent.Agent, error) {
	if op == errcode.Purge {
		if err := r.s.q.LockAgentRuntimeObject(ctx, tx, id.UUID()); err != nil {
			return agent.Agent{}, db.TranslateError(err, agent.Type(), op)
		}
	}
	got, err := r.s.q.LockAgent(ctx, tx, id)
	if err != nil {
		return agent.Agent{}, db.TranslateError(err, agent.Type(), op)
	}
	a, err := r.s.complete(ctx, tx, sqlgen.GetAgentRow(got), op)
	if err != nil || op != errcode.Purge {
		return a, err
	}
	if err := agent.CheckPurgeable(a.Status); err != nil {
		return agent.Agent{}, err
	}
	n, err := r.s.q.CountKernelsOfAgent(ctx, tx, &id)
	if err != nil {
		return agent.Agent{}, db.TranslateError(err, agent.Type(), op)
	}
	replicas, err := r.s.q.CountReplicasOfAgent(ctx, tx, &id)
	if err != nil {
		return agent.Agent{}, db.TranslateError(err, agent.Type(), op)
	}
	if n > 0 || replicas > 0 {
		return agent.Agent{}, agent.PurgeReferred(n, replicas)
	}
	return a, nil
}

func (r agentRows) PurgeRow(id entity.AgentID) row.Purger { return purgeSpec{s: r.s, id: id} }

func (agentRows) Updatable(agent.Agent) error { return nil }

func (r agentRows) UpdateRow(id entity.AgentID, in agent.UpdateInput) row.Updater[agent.Agent] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (agentRows) SearchOp() rbac.GlobalOp { return agent.SearchOperation() }

func (r agentRows) Searcher() *search.Searcher[agent.Agent] { return r.s.searcher }

func (r agentRows) SearchQuery(in agent.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

// Fill reads the status and the resources of the agents of a page.
func (r agentRows) Fill(ctx context.Context, tx pgx.Tx, items []agent.Agent) error {
	return r.s.fill(ctx, tx, items, errcode.Search)
}

// complete converts a row and reads its status and resources.
func (s *Store) complete(ctx context.Context, tx pgx.Tx, r sqlgen.GetAgentRow, op errcode.Operation) (agent.Agent, error) {
	a, err := toAgent(r)
	if err != nil {
		return agent.Agent{}, err
	}
	list := []agent.Agent{a}
	if err := s.fill(ctx, tx, list, op); err != nil {
		return agent.Agent{}, err
	}
	return list[0], nil
}

// fill sets the status and the resources of the agents in place, with two statements.
func (s *Store) fill(ctx context.Context, tx pgx.Tx, items []agent.Agent, op errcode.Operation) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, a := range items {
		ids[i] = a.ID.UUID()
	}
	states, err := s.q.ListAgentStatuses(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, agent.Type(), op)
	}
	status := make(map[uuid.UUID]agent.Status, len(states))
	for _, st := range states {
		if st.ObservedState.Valid {
			status[st.TargetID] = agent.Status(st.ObservedState.String)
		}
	}
	rows, err := s.q.ListAgentResources(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, agent.Type(), op)
	}
	resources := make(map[entity.AgentID][]agent.Resource, len(items))
	for _, r := range rows {
		resources[r.AgentID] = append(resources[r.AgentID], toResource(r))
	}
	for i := range items {
		items[i].Status = status[items[i].ID.UUID()]
		items[i].Resources = resources[items[i].ID]
		if items[i].Resources == nil {
			items[i].Resources = []agent.Resource{}
		}
	}
	return nil
}

func toResource(r sqlgen.ListAgentResourcesRow) agent.Resource {
	return agent.Resource{
		ID: entity.NewFieldID[agent.ResourceKind](r.ID), AgentID: r.AgentID, SlotName: r.SlotName,
		Capacity: r.Capacity, Prereserved: r.Prereserved, Reserved: r.Reserved, Used: r.Used, Free: r.Free,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}

func toAgent(r sqlgen.GetAgentRow) (agent.Agent, error) {
	a := agent.Agent{
		ID: r.ID, Name: r.Name, ResourceGroupID: r.ResourceGroupID, Schedulable: r.Schedulable,
		FirstContactAt: timePtr(r.FirstContactAt), Region: textPtr(r.Region), Addr: textPtr(r.Addr),
		PublicHost: textPtr(r.PublicHost), Architecture: r.Architecture, Version: r.Version,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	plugins, err := decodePlugins(r.ComputePlugins)
	if err != nil {
		return agent.Agent{}, err
	}
	a.ComputePlugins = plugins
	return a, nil
}

// decodePlugins reads the compute_plugins object: the name of each plugin and its value as a
// JSON text, in the order of the names.
func decodePlugins(raw []byte) ([]agent.ComputePlugin, error) {
	var m map[string]json.RawMessage
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, errcode.NewEntity(agent.Type(), errcode.Read, errcode.Internal).Wrap(err)
		}
	}
	out := make([]agent.ComputePlugin, 0, len(m))
	for name, v := range m {
		out = append(out, agent.ComputePlugin{Name: name, Value: string(v)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}
