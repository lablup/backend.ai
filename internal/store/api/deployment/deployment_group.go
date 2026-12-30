package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// deploymentGroupRows is the deployment_groups table as the standard operations see it:
// standard.BulkRows, standard.Immediate, standard.Searchable and standard.Filler. No read of it
// takes the spec of a component.
type deploymentGroupRows struct{ s *Store }

func (deploymentGroupRows) Type() entity.Type { return deploymentgroup.Kind{}.Type() }

func (deploymentGroupRows) Ops() standard.Ops {
	return standard.Ops{
		Get: deployment.GetDeploymentGroupOperation(), BulkGet: deployment.BulkGetDeploymentGroupOperation(),
		Purge: deployment.PurgeDeploymentGroupOperation(), PartialBulkPurge: deployment.PartialBulkPurgeDeploymentGroupOperation(),
	}
}

func (deploymentGroupRows) ValidateIDs(op errcode.Operation, ids []deploymentgroup.DeploymentGroupID) error {
	return deployment.ValidateDeploymentGroupIDs(op, ids)
}

func (r deploymentGroupRows) Read(ctx context.Context, tx pgx.Tx, id deploymentgroup.DeploymentGroupID, op errcode.Operation) (deployment.DeploymentGroup, error) {
	got, err := r.ReadMany(ctx, tx, []deploymentgroup.DeploymentGroupID{id}, op)
	if err != nil {
		return deployment.DeploymentGroup{}, err
	}
	g, ok := got[id]
	if !ok {
		return deployment.DeploymentGroup{}, deployment.DeploymentGroupNotFound(op)
	}
	return g, nil
}

func (r deploymentGroupRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []deploymentgroup.DeploymentGroupID, op errcode.Operation) (map[deploymentgroup.DeploymentGroupID]deployment.DeploymentGroup, error) {
	rows, err := r.s.q.GetDeploymentGroups(ctx, tx, groupUUIDs(ids))
	if err != nil {
		return nil, db.TranslateError(err, r.Type(), op)
	}
	items := make([]deployment.DeploymentGroup, len(rows))
	for i, g := range rows {
		items[i] = toDeploymentGroup(g)
	}
	if err := r.Fill(ctx, tx, items); err != nil {
		return nil, err
	}
	out := make(map[deploymentgroup.DeploymentGroupID]deployment.DeploymentGroup, len(items))
	for _, g := range items {
		out[g.ID] = g
	}
	return out, nil
}

func toDeploymentGroup(r sqlgen.DeploymentGroup) deployment.DeploymentGroup {
	g := deployment.DeploymentGroup{
		ID: r.ID, Name: r.Name, ProjectID: r.ProjectID, OwnerID: r.OwnerID, CreatorID: r.CreatorID,
		DesiredState: deployment.DesiredState(r.DesiredState), State: deployment.DeploymentGroupState(r.State),
		DependencyTimeoutSeconds: r.DependencyTimeoutSeconds, StateChangedAt: r.StateChangedAt.Time,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.TerminatedAt.Valid {
		g.TerminatedAt = &r.TerminatedAt.Time
	}
	return g
}

func groupUUIDs(ids []deploymentgroup.DeploymentGroupID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

// Fill sets the components of each group with two statements, whatever the number of groups.
func (r deploymentGroupRows) Fill(ctx context.Context, tx pgx.Tx, items []deployment.DeploymentGroup) error {
	ids := make([]uuid.UUID, len(items))
	for i, g := range items {
		ids[i] = g.ID.UUID()
	}
	components, err := r.s.q.ListDeploymentGroupComponents(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, r.Type(), errcode.Read)
	}
	dependencies, err := r.s.q.ListDeploymentGroupDependencies(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, r.Type(), errcode.Read)
	}
	dependsOn := map[uuid.UUID][]string{}
	for _, d := range dependencies {
		dependsOn[d.ComponentID] = append(dependsOn[d.ComponentID], d.DependsOn)
	}
	byGroup := map[deploymentgroup.DeploymentGroupID][]deployment.DeploymentGroupComponent{}
	for _, c := range components {
		byGroup[c.DeploymentGroupID] = append(byGroup[c.DeploymentGroupID], deployment.DeploymentGroupComponent{
			Name: c.Name, Kind: deployment.DeploymentGroupComponentKind(c.Kind), State: deployment.DeploymentGroupComponentState(c.State),
			DeploymentID: c.DeploymentID, DependsOn: dependsOn[c.ID], CreatedAt: c.CreatedAt.Time,
		})
	}
	for i := range items {
		items[i].Components = byGroup[items[i].ID]
	}
	return nil
}

// Lock holds the group row until the end of the transaction and reads the group.
func (r deploymentGroupRows) Lock(ctx context.Context, tx pgx.Tx, id deploymentgroup.DeploymentGroupID, op errcode.Operation) (deployment.DeploymentGroup, error) {
	if _, err := r.s.lockDeploymentGroup(ctx, tx, id, op); err != nil {
		return deployment.DeploymentGroup{}, err
	}
	return r.Read(ctx, tx, id, op)
}

func (s *Store) lockDeploymentGroup(ctx context.Context, tx pgx.Tx, id deploymentgroup.DeploymentGroupID, op errcode.Operation) (sqlgen.LockDeploymentGroupRow, error) {
	got, found, err := db.Optional(s.q.LockDeploymentGroup(ctx, tx, id))
	switch {
	case err != nil:
		return got, db.TranslateError(err, deploymentgroup.Kind{}.Type(), op)
	case !found:
		return got, deployment.DeploymentGroupNotFound(op)
	}
	return got, nil
}

func (r deploymentGroupRows) PurgeRow(id deploymentgroup.DeploymentGroupID) row.Purger {
	return deploymentGroupPurger{s: r.s, id: id}
}

// deploymentGroupPurger deletes a group. row.Purge tears down its graph node. The deployments
// of its components stay.
type deploymentGroupPurger struct {
	s  *Store
	id deploymentgroup.DeploymentGroupID
}

func (p deploymentGroupPurger) Conflicts() []row.Conflict {
	return []row.Conflict{deploymentGroupNotTerminated(p)}
}

func (p deploymentGroupPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	// The tokens of the dependencies go first: none without an expiry is left without one.
	if err := p.s.q.DeleteDeploymentGroupTokens(ctx, tx, p.id); err != nil {
		return false, db.TranslateError(err, deploymentgroup.Kind{}.Type(), errcode.Purge)
	}
	n, err := p.s.q.DeleteDeploymentGroup(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, deploymentgroup.Kind{}.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p deploymentGroupPurger) Target() entity.RuntimeID { return p.id.Runtime() }

func (deploymentGroupPurger) Guards() []row.Guard { return nil }

type deploymentGroupNotTerminated struct {
	s  *Store
	id deploymentgroup.DeploymentGroupID
}

func (c deploymentGroupNotTerminated) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	got, err := deploymentGroupRows{s: c.s}.Read(ctx, tx, c.id, errcode.Purge)
	if err != nil {
		return false, err
	}
	return deployment.CheckPurgeableDeploymentGroup(got.State) != nil, nil
}

func (deploymentGroupNotTerminated) Err() error {
	return deployment.CheckPurgeableDeploymentGroup(deployment.DeploymentGroupTerminating)
}

// GetDeploymentGroup returns a group with its components, with the READ of it.
func (s *Store) GetDeploymentGroup(ctx context.Context, id deploymentgroup.DeploymentGroupID) (deployment.DeploymentGroup, error) {
	return standard.Get(ctx, s.std, deploymentGroupRows{s: s}, id)
}

// BulkGetDeploymentGroup reads each group of ids. One the acting user cannot read or that does
// not exist is in Failed.
func (s *Store) BulkGetDeploymentGroup(ctx context.Context, ids []deploymentgroup.DeploymentGroupID) (query.Partial[deploymentgroup.DeploymentGroupID, deployment.DeploymentGroup], error) {
	return standard.BulkGet(ctx, s.std, deploymentGroupRows{s: s}, ids)
}

// PurgeDeploymentGroup deletes a terminated group, with the HARD_DELETE of it.
func (s *Store) PurgeDeploymentGroup(ctx context.Context, id deploymentgroup.DeploymentGroupID) (deployment.DeploymentGroup, error) {
	return standard.PurgeNow(ctx, s.std, deploymentGroupRows{s: s}, id)
}

// PartialBulkPurgeDeploymentGroup purges each group of ids.
func (s *Store) PartialBulkPurgeDeploymentGroup(ctx context.Context, ids []deploymentgroup.DeploymentGroupID) (query.Partial[deploymentgroup.DeploymentGroupID, deployment.DeploymentGroup], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, deploymentGroupRows{s: s}, ids)
}

// deploymentGroupScanner reads a row of deployment_groups. The components are filled after the
// page.
type deploymentGroupScanner struct{}

func (deploymentGroupScanner) Scan(r search.Row) (deployment.DeploymentGroup, error) {
	var g deployment.DeploymentGroup
	var state, desired string
	if err := r.Scan(&g.ID, &g.Name, &g.ProjectID, &g.OwnerID, &g.CreatorID, &state, &desired,
		&g.DependencyTimeoutSeconds, &g.StateChangedAt, &g.CreatedAt, &g.UpdatedAt, &g.TerminatedAt); err != nil {
		return deployment.DeploymentGroup{}, err
	}
	g.State, g.DesiredState = deployment.DeploymentGroupState(state), deployment.DesiredState(desired)
	return g, nil
}

func (s *Store) initDeploymentGroups() error {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.DeploymentGroups, Entity: deploymentgroup.Kind{}.Type(), ID: schema.DeploymentGroupsID,
		CreatedAt: schema.DeploymentGroupsCreatedAt,
	})
	if err != nil {
		return err
	}
	s.deploymentGroupSpec, s.deploymentGroupSearcher = spec, search.New(spec, deploymentGroupScanner{})
	s.deploymentGroupOrders = search.OrderMap[deployment.DeploymentGroupOrder]{
		deployment.OrderDeploymentGroupCreatedAt: search.Col(schema.DeploymentGroupsCreatedAt),
		deployment.OrderDeploymentGroupUpdatedAt: search.Col(schema.DeploymentGroupsUpdatedAt),
		deployment.OrderDeploymentGroupName:      search.Col(schema.DeploymentGroupsName),
		deployment.OrderDeploymentGroupState:     search.Col(schema.DeploymentGroupsState),
	}
	return nil
}

func deploymentGroupCond(f deployment.DeploymentGroupFilter) search.Cond {
	var cs []search.Cond
	if f.Name != nil {
		cs = append(cs, search.Match(schema.DeploymentGroupsName, *f.Name))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.DeploymentGroupsState, f.State))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentGroupsCreatedAt, *f.CreatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(mapConds(f.And, deploymentGroupCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(mapConds(f.Or, deploymentGroupCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(mapConds(f.Not, deploymentGroupCond)...)))
	}
	return search.And(cs...)
}

// deploymentGroupScopeCond holds for the groups of any of the scopes: the domain of the
// project, the project or the owner.
func deploymentGroupScopeCond(scopes []entity.RuntimeID) search.Cond {
	cs := make([]search.Cond, 0, len(scopes))
	for _, sc := range scopes {
		switch sc.Type {
		case entity.DomainKind{}.Type():
			link := search.Link{Child: schema.ProjectsID, Parent: schema.DeploymentGroupsProjectID}
			cs = append(cs, search.Reach([]search.Link{link}, search.Eq(schema.ProjectsDomainID, entity.NewID[entity.DomainKind](sc.UUID))))
		case entity.ProjectKind{}.Type():
			cs = append(cs, search.Eq(schema.DeploymentGroupsProjectID, entity.NewID[entity.ProjectKind](sc.UUID)))
		case entity.UserKind{}.Type():
			cs = append(cs, search.Eq(schema.DeploymentGroupsOwnerID, entity.NewID[entity.UserKind](sc.UUID)))
		}
	}
	return search.Or(cs...)
}

func (deploymentGroupRows) SearchOp() rbac.GlobalOp {
	return deployment.SearchDeploymentGroupsOperation()
}

func (r deploymentGroupRows) Searcher() *search.Searcher[deployment.DeploymentGroup] {
	return r.s.deploymentGroupSearcher
}

func (r deploymentGroupRows) SearchQuery(in deployment.DeploymentGroupSearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.deploymentGroupSpec, r.s.deploymentGroupOrders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	columns := []schema.AnyCol{
		schema.DeploymentGroupsID, schema.DeploymentGroupsName, schema.DeploymentGroupsProjectID, schema.DeploymentGroupsOwnerID,
		schema.DeploymentGroupsCreatorID, schema.DeploymentGroupsState, schema.DeploymentGroupsDesiredState,
		schema.DeploymentGroupsDependencyTimeoutSeconds, schema.DeploymentGroupsStateChangedAt,
		schema.DeploymentGroupsCreatedAt, schema.DeploymentGroupsUpdatedAt, schema.DeploymentGroupsTerminatedAt,
	}
	return search.Query{Where: deploymentGroupCond(in.Filter), Order: order, Page: in.Page, Columns: columns, Skip: in.Skip}, nil
}

// GlobalSearchDeploymentGroups searches the groups of the whole table (a superadmin or a
// monitor).
func (s *Store) GlobalSearchDeploymentGroups(ctx context.Context, in deployment.DeploymentGroupSearchInput) (query.Result[deployment.DeploymentGroup], error) {
	return standard.GlobalSearch(ctx, s.std, deploymentGroupRows{s: s}, in)
}

// ScopedSearchDeploymentGroups searches the groups of the domains, projects and users of the
// scope. A user scope is the groups the user owns. The caller needs the READ of deployment
// groups in every scope.
func (s *Store) ScopedSearchDeploymentGroups(ctx context.Context, scope deployment.Scope, in deployment.DeploymentGroupSearchInput) (query.Result[deployment.DeploymentGroup], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedDeploymentGroupRead{rows: deploymentGroupRows{s: s}, scopes: scope.Runtime(), in: in})
}

// MySearchDeploymentGroups is the ScopedSearchDeploymentGroups of the user scope of the acting
// user.
func (s *Store) MySearchDeploymentGroups(ctx context.Context, in deployment.DeploymentGroupSearchInput) (query.Result[deployment.DeploymentGroup], error) {
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[deployment.DeploymentGroup]{}, errcode.NewEntity(deploymentgroup.Kind{}.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedSearchDeploymentGroups(ctx, deployment.Scope{Users: []entity.UserID{actor.ID}}, in)
}

type scopedDeploymentGroupRead struct {
	rows   deploymentGroupRows
	scopes []entity.RuntimeID
	in     deployment.DeploymentGroupSearchInput
}

func (r scopedDeploymentGroupRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: deployment.ScopedSearchDeploymentGroupsOperation(), Scopes: r.scopes}
}

func (scopedDeploymentGroupRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedDeploymentGroupRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[deployment.DeploymentGroup], error) {
	q, err := r.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[deployment.DeploymentGroup]{}, err
	}
	q.Where = search.And(q.Where, deploymentGroupScopeCond(g.Scopes))
	res, err := r.rows.Searcher().Global(ctx, tx, q)
	if err != nil {
		return query.Result[deployment.DeploymentGroup]{}, err
	}
	if len(res.Items) > 0 {
		if err := r.rows.Fill(ctx, tx, res.Items); err != nil {
			return query.Result[deployment.DeploymentGroup]{}, err
		}
	}
	return res, nil
}
