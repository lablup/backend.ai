package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func groupColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ReplicaGroupsID, schema.ReplicaGroupsDeploymentID, schema.ReplicaGroupsCurrentRevisionID,
		schema.ReplicaGroupsTargetRevisionID, schema.ReplicaGroupsDesiredCurrentReplicaCount,
		schema.ReplicaGroupsDesiredTargetReplicaCount, schema.ReplicaGroupsTrafficWeight, schema.ReplicaGroupsSessionGroupID,
		schema.ReplicaGroupsState, schema.ReplicaGroupsCreatedAt, schema.ReplicaGroupsUpdatedAt,
	}
}

type groupScanner struct{}

func (groupScanner) Scan(r search.Row) (deployment.Group, error) {
	var g deployment.Group
	var id uuid.UUID
	var state string
	if err := r.Scan(&id, &g.DeploymentID, &g.CurrentRevisionID, &g.TargetRevisionID, &g.DesiredCurrentReplicaCount,
		&g.DesiredTargetReplicaCount, &g.TrafficWeight, &g.SessionGroupID, &state, &g.CreatedAt, &g.UpdatedAt); err != nil {
		return deployment.Group{}, err
	}
	g.ID, g.State = entity.NewID[deployment.ReplicaGroupKind](id), deployment.GroupState(state)
	return g, nil
}

func replicaColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ReplicasID, schema.ReplicasDeploymentID, schema.ReplicasReplicaGroupID, schema.ReplicasRevisionID,
		schema.ReplicasState, schema.ReplicasTraffic, schema.ReplicasCreatedAt, schema.ReplicasUpdatedAt,
		schema.ReplicasAgentID, schema.ReplicasReason, schema.ReplicasStartedAt, schema.ReplicasTerminatedAt,
	}
}

type replicaScanner struct{}

func (replicaScanner) Scan(r search.Row) (deployment.Replica, error) {
	var v deployment.Replica
	var id, group uuid.UUID
	var state, traffic string
	if err := r.Scan(&id, &v.DeploymentID, &group, &v.RevisionID, &state, &traffic, &v.CreatedAt, &v.UpdatedAt,
		&v.AgentID, &v.Reason, &v.StartedAt, &v.TerminatedAt); err != nil {
		return deployment.Replica{}, err
	}
	v.ID, v.ReplicaGroupID = entity.NewID[deployment.ReplicaKind](id), entity.NewID[deployment.ReplicaGroupKind](group)
	v.State, v.Traffic = deployment.ReplicaState(state), deployment.Traffic(traffic)
	return v, nil
}

func (s *Store) initGroups() error {
	gspec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ReplicaGroups, Entity: deployment.Type(), ID: schema.ReplicaGroupsID, CreatedAt: schema.ReplicaGroupsCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{deployment.Type(): schema.ReplicaGroupsDeploymentID},
	})
	if err != nil {
		return err
	}
	s.groupSpec = gspec
	s.groupSearch = searchOf[deployment.Group]{searcher: search.New(gspec, groupScanner{})}
	s.groupOrders = search.OrderMap[deployment.GroupOrder]{
		deployment.OrderGroupCreatedAt: search.Col(schema.ReplicaGroupsCreatedAt),
		deployment.OrderGroupUpdatedAt: search.Col(schema.ReplicaGroupsUpdatedAt),
	}
	rspec, err := search.NewSpec(search.SpecOptions{
		Table: schema.Replicas, Entity: deployment.Type(), ID: schema.ReplicasID, CreatedAt: schema.ReplicasCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{deployment.Type(): schema.ReplicasDeploymentID},
	})
	if err != nil {
		return err
	}
	s.replicaSpec = rspec
	s.replicaSearch = searchOf[deployment.Replica]{searcher: search.New(rspec, replicaScanner{}), fill: s.fillReplicas}
	s.replicaOrders = search.OrderMap[deployment.ReplicaOrder]{
		deployment.OrderReplicaCreatedAt: search.Col(schema.ReplicasCreatedAt),
		deployment.OrderReplicaUpdatedAt: search.Col(schema.ReplicasUpdatedAt),
	}
	return nil
}

func groupCond(f deployment.GroupFilter) search.Cond {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, uuidFilterCond(schema.ReplicaGroupsID, *f.ID, plainUUID, false))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ReplicaGroupsState, f.State))
	}
	if f.CurrentRevisionID != nil {
		cs = append(cs, uuidFilterCond(schema.ReplicaGroupsCurrentRevisionID, *f.CurrentRevisionID, plainUUID, true))
	}
	if f.TargetRevisionID != nil {
		cs = append(cs, uuidFilterCond(schema.ReplicaGroupsTargetRevisionID, *f.TargetRevisionID, plainUUID, true))
	}
	if f.TrafficWeight != nil {
		cs = append(cs, search.Int(schema.ReplicaGroupsTrafficWeight, *f.TrafficWeight))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ReplicaGroupsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ReplicaGroupsUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// replicaCond turns a replica filter into a condition. A filter on the session or the health
// state reads another table with Exists on the id of the replica: inside a relation of the
// deployment filter that is the Link.ID of the replica link (deploymentRelation).
func replicaCond(f deployment.ReplicaFilter) search.Cond {
	var cs []search.Cond
	if f.SessionID != nil {
		cs = append(cs, search.Exists(schema.SessionsReplicaID, uuidFilterCond(schema.SessionsID, *f.SessionID, entity.NewID[entity.SessionKind], false)))
	}
	if f.HealthState != nil {
		cs = append(cs, search.Exists(schema.RuntimeObjectsTargetID, search.And(
			search.Eq(schema.RuntimeObjectsExternalKind, deployment.HealthCheckObjectKind), search.Eq(schema.RuntimeObjectsTargetType, "replica"),
			search.Match(schema.RuntimeObjectsObservedState, *f.HealthState))))
	}
	if f.ID != nil {
		cs = append(cs, uuidFilterCond(schema.ReplicasID, *f.ID, plainUUID, false))
	}
	if f.DeploymentID != nil {
		cs = append(cs, uuidFilterCond(schema.ReplicasDeploymentID, *f.DeploymentID, entity.NewID[entity.DeploymentKind], false))
	}
	if f.ReplicaGroupID != nil {
		cs = append(cs, uuidFilterCond(schema.ReplicasReplicaGroupID, *f.ReplicaGroupID, plainUUID, false))
	}
	if f.RevisionID != nil {
		cs = append(cs, uuidFilterCond(schema.ReplicasRevisionID, *f.RevisionID, plainUUID, true))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ReplicasState, f.State))
	}
	if f.Traffic != nil {
		cs = append(cs, enumCond(schema.ReplicasTraffic, f.Traffic))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ReplicasCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ReplicasUpdatedAt, *f.UpdatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(mapConds(f.And, replicaCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(mapConds(f.Or, replicaCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(mapConds(f.Not, replicaCond)...)))
	}
	return search.And(cs...)
}

// SearchGroups searches the replica groups of one deployment, with the READ of it.
func (s *Store) SearchGroups(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.GroupFilter, deployment.GroupOrder]) (query.Result[deployment.Group], error) {
	order, err := search.Resolve(s.groupSpec, s.groupOrders, in.Order)
	if err != nil {
		return query.Result[deployment.Group]{}, err
	}
	q := search.Query{Where: groupCond(in.Filter), Order: order, Page: in.Page, Skip: in.Skip, Columns: groupColumns()}
	return pipeline.Read(ctx, s.std.Pipeline, childRead[deployment.Group]{req: rbac.SingleRequirement{Op: deployment.SearchGroupsOperation(), ID: id.Runtime()}, run: s.groupSearch.scoped(toRuntime(id), q)})
}

func (s *Store) replicaQuery(in deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]) (search.Query, error) {
	order, err := search.Resolve(s.replicaSpec, s.replicaOrders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: replicaCond(in.Filter), Order: order, Page: in.Page, Skip: in.Skip, Columns: replicaColumns()}, nil
}

// SearchReplicas searches the replicas of one deployment, with the READ of it. A filter on
// ReplicaGroupID reads the replicas of one group.
func (s *Store) SearchReplicas(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]) (query.Result[deployment.Replica], error) {
	q, err := s.replicaQuery(in)
	if err != nil {
		return query.Result[deployment.Replica]{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, childRead[deployment.Replica]{req: rbac.SingleRequirement{Op: deployment.SearchReplicasOperation(), ID: id.Runtime()}, run: s.replicaSearch.scoped(toRuntime(id), q)})
}

// AdminSearchReplicas searches the replicas of the whole table (a superadmin or a monitor).
func (s *Store) AdminSearchReplicas(ctx context.Context, in deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]) (query.Result[deployment.Replica], error) {
	q, err := s.replicaQuery(in)
	if err != nil {
		return query.Result[deployment.Replica]{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, childRead[deployment.Replica]{req: rbac.GlobalRequirement{Op: deployment.AdminSearchReplicasOperation()}, run: s.replicaSearch.global(q)})
}

// fillReplicas reads the session and the health state of the replicas in one statement each.
func (s *Store) fillReplicas(ctx context.Context, tx pgx.Tx, items []deployment.Replica) error {
	typ, op := deployment.Type(), errcode.Read
	ids := make([]uuid.UUID, len(items))
	at := make(map[uuid.UUID]int, len(items))
	for i, v := range items {
		ids[i] = v.ID.UUID()
		at[ids[i]] = i
	}
	sessions, err := s.q.ReplicaSessions(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	for _, r := range sessions {
		if !r.ReplicaID.Valid {
			continue
		}
		id := r.ID
		items[at[r.ReplicaID.UUID]].SessionID = &id
	}
	health, err := s.q.ReplicaHealthStates(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	for _, h := range health {
		if h.ObservedState.Valid {
			state := h.ObservedState.String
			items[at[h.TargetID]].HealthState = &state
		}
	}
	return nil
}

// GetGroup reads a replica group by id with the READ of its deployment.
func (s *Store) GetGroup(ctx context.Context, id deployment.ReplicaGroupID) (deployment.Group, error) {
	return pipeline.Read(ctx, s.std.Pipeline, groupRead{s: s, id: id})
}

type groupRead struct {
	s  *Store
	id deployment.ReplicaGroupID
}

func (groupRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: deployment.GetGroupOperation()}
}

func (groupRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r groupRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := r.s.q.ReplicaGroupOwners(ctx, tx, []uuid.UUID{r.id.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), errcode.Read)
	}
	if len(owners) == 0 {
		return nil, deployment.NotFound(errcode.Read)
	}
	return []entity.RuntimeID{owners[0].DeploymentID.Runtime()}, nil
}

func (r groupRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.Group, error) {
	return r.s.readGroup(ctx, tx, r.id, errcode.Read)
}

func (s *Store) readGroup(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID, op errcode.Operation) (deployment.Group, error) {
	got, err := s.q.GetReplicaGroup(ctx, tx, id.UUID())
	if err != nil {
		return deployment.Group{}, db.TranslateError(err, deployment.Type(), op)
	}
	g := deployment.Group{
		ID: id, DeploymentID: got.DeploymentID, DesiredCurrentReplicaCount: got.DesiredCurrentReplicaCount,
		DesiredTargetReplicaCount: got.DesiredTargetReplicaCount, TrafficWeight: got.TrafficWeight, SessionGroupID: got.SessionGroupID,
		State: deployment.GroupState(got.State), CreatedAt: got.CreatedAt.Time, UpdatedAt: got.UpdatedAt.Time,
	}
	if got.CurrentRevisionID.Valid {
		g.CurrentRevisionID = &got.CurrentRevisionID.UUID
	}
	if got.TargetRevisionID.Valid {
		g.TargetRevisionID = &got.TargetRevisionID.UUID
	}
	return g, nil
}

// GetReplica reads a replica by id with the READ of its deployment.
func (s *Store) GetReplica(ctx context.Context, id deployment.ReplicaID) (deployment.Replica, error) {
	return pipeline.Read(ctx, s.std.Pipeline, replicaRead{s: s, id: id})
}

type replicaRead struct {
	s  *Store
	id deployment.ReplicaID
}

func (replicaRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: deployment.GetReplicaOperation()}
}

func (replicaRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r replicaRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := r.s.q.ReplicaOwners(ctx, tx, []uuid.UUID{r.id.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), errcode.Read)
	}
	if len(owners) == 0 {
		return nil, deployment.NotFound(errcode.Read)
	}
	return []entity.RuntimeID{owners[0].DeploymentID.Runtime()}, nil
}

func (r replicaRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.Replica, error) {
	got, err := r.s.q.GetReplica(ctx, tx, r.id.UUID())
	if err != nil {
		return deployment.Replica{}, db.TranslateError(err, deployment.Type(), errcode.Read)
	}
	v := deployment.Replica{
		ID: r.id, DeploymentID: got.DeploymentID, ReplicaGroupID: entity.NewID[deployment.ReplicaGroupKind](got.ReplicaGroupID),
		State: deployment.ReplicaState(got.State), Traffic: deployment.Traffic(got.Traffic), CreatedAt: got.CreatedAt.Time, UpdatedAt: got.UpdatedAt.Time,
	}
	if got.RevisionID.Valid {
		v.RevisionID = &got.RevisionID.UUID
	}
	v.AgentID = got.AgentID
	if got.Reason.Valid {
		v.Reason = &got.Reason.String
	}
	if got.StartedAt.Valid {
		v.StartedAt = &got.StartedAt.Time
	}
	if got.TerminatedAt.Valid {
		v.TerminatedAt = &got.TerminatedAt.Time
	}
	items := []deployment.Replica{v}
	if err := r.s.fillReplicas(ctx, tx, items); err != nil {
		return deployment.Replica{}, err
	}
	return items[0], nil
}

// UpdateGroupWeight changes the traffic weight of the target replica group of a deployment
// under way, with the UPDATE of the deployment. The primary group takes the rest of the
// weight. A weight the group has already is not written and does not wake the worker.
func (s *Store) UpdateGroupWeight(ctx context.Context, id deployment.ReplicaGroupID, weight int32) (deployment.Group, error) {
	if err := deployment.ValidateWeight(weight); err != nil {
		return deployment.Group{}, err
	}
	var changed bool
	g, err := pipeline.Write(ctx, s.std.Pipeline, weightWrite{s: s, id: id, weight: weight, changed: &changed})
	if err != nil {
		return deployment.Group{}, err
	}
	if changed {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return g, nil
}

type weightWrite struct {
	s      *Store
	id     deployment.ReplicaGroupID
	weight int32
	// changed is set when a weight differed and was written.
	changed *bool
}

func (weightWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: deployment.UpdateGroupOperation()}
}

func (w weightWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := w.s.q.ReplicaGroupOwners(ctx, tx, []uuid.UUID{w.id.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), errcode.Update)
	}
	if len(owners) == 0 {
		return nil, deployment.NotFound(errcode.Update)
	}
	return []entity.RuntimeID{owners[0].DeploymentID.Runtime()}, nil
}

func (weightWrite) AuditTargets(g deployment.Group) []entity.RuntimeID {
	return []entity.RuntimeID{g.DeploymentID.Runtime()}
}

func (w weightWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.Group, error) {
	typ, op, s := deployment.Type(), errcode.Update, w.s
	cur, found, err := db.Optional(s.q.LockReplicaGroupForWeight(ctx, tx, w.id.UUID()))
	switch {
	case err != nil:
		return deployment.Group{}, db.TranslateError(err, typ, op)
	case !found:
		return deployment.Group{}, deployment.NotFound(op)
	}
	isTarget := cur.TargetReplicaGroupID.Valid && cur.TargetReplicaGroupID.UUID == w.id.UUID()
	check := deployment.WeightChange{
		Strategy: cur.Strategy, Settings: cur.StrategySettings, Desired: deployment.DesiredState(cur.DesiredState), IsTarget: isTarget, State: deployment.GroupState(cur.State),
	}
	if err := check.Check(); err != nil {
		return deployment.Group{}, err
	}
	set := func(id uuid.UUID, weight int32) error {
		n, err := s.q.SetGroupWeight(ctx, tx, sqlgen.SetGroupWeightParams{ID: id, Weight: weight})
		if err != nil {
			return db.TranslateError(err, typ, op)
		}
		*w.changed = *w.changed || n > 0
		return nil
	}
	if err := set(w.id.UUID(), w.weight); err != nil {
		return deployment.Group{}, err
	}
	if cur.PrimaryReplicaGroupID.Valid && cur.PrimaryReplicaGroupID.UUID != w.id.UUID() {
		if err := set(cur.PrimaryReplicaGroupID.UUID, deployment.MaxTrafficWeight-w.weight); err != nil {
			return deployment.Group{}, err
		}
	}
	if *w.changed {
		if err := s.claim.PendRatio(ctx, tx, []uuid.UUID{cur.DeploymentID.UUID()}); err != nil {
			return deployment.Group{}, err
		}
	}
	return s.readGroup(ctx, tx, w.id, op)
}
