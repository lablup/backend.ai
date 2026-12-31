package deploymentstore

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

const (
	projectStateReady = "ready"
	emptySettings     = "{}"
)

// checkNoModel refuses a revision of the deployment API that names a model: a model revision is
// written with the model deployment API.
func checkNoModel(op errcode.Operation, in deployment.RevisionInput) error {
	if !in.NamesModel() {
		return nil
	}
	return errcode.NewEntity(deployment.Type(), op, errcode.InvalidInput).WithMsg("a deployment takes no model: use the model deployment API")
}

// Create makes a deployment with its permission graph node in the project, its session
// group, its primary replica group (the whole traffic, no revision) and its first revision,
// which is the target revision. The gate is the CREATE of deployments in the project, with the
// READ of the image and of each folder the revision names and of each agent linked. The
// acting user is the creator and the owner. After the commit it wakes the worker, which
// deploys the target revision.
func (s *Store) Create(ctx context.Context, in deployment.CreateInput) (deployment.Deployment, error) {
	if err := checkNoModel(errcode.Create, in.Revision); err != nil {
		return deployment.Deployment{}, err
	}
	if err := in.Validate(); err != nil {
		return deployment.Deployment{}, err
	}
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return deployment.Deployment{}, errcode.NewEntity(deployment.Type(), errcode.Create, errcode.Unauthorized).WithMsg("no acting user")
	}
	base := createWrite{s: s, in: in, user: actor.ID}
	d, err := pipeline.Write(ctx, s.std.Pipeline, base)
	if err != nil {
		return deployment.Deployment{}, err
	}
	s.std.Wakeup.Notify(deployment.Type())
	return d, nil
}

// createWrite is the write of Create. The audit entry names the deployment it made.
type createWrite struct {
	s    *Store
	in   deployment.CreateInput
	user entity.UserID
	// images are the preset images of the revision, for its references.
	images presetImages
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: deployment.CreateOperation(), Scopes: []entity.RuntimeID{w.in.ProjectID.Runtime()}}
}

// References are the READ of the image and the folders of the revision and of each agent, and
// the CREATE of an ingress in the project unless the request lists no ingress frontend. The
// CREATE is asked whether or not the preset, the recipe and the ports lead to an ingress.
func (w createWrite) References() []rbac.Requirement {
	refs := revisionReferences(errcode.Create, w.in.Revision, w.images)
	refs = append(refs, recipeReferences(errcode.Create, w.in.Started)...)
	for _, id := range w.in.AgentIDs {
		refs = append(refs, rbac.SingleRequirement{Op: deployment.ReadAgentOperation(errcode.Create), ID: id.Runtime()})
	}
	if w.in.Frontends == nil || len(w.in.Frontends) > 0 {
		refs = append(refs, rbac.ScopeRequirement{Op: ingressfrontend.CreateIngressInProjectOperation(), Scopes: []entity.RuntimeID{w.in.ProjectID.Runtime()}})
	}
	return refs
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.Deployment, error) {
	if err := w.s.lockStartRecipe(ctx, tx, errcode.Create, w.in.Started); err != nil {
		return deployment.Deployment{}, err
	}
	d, err := row.Create(ctx, w.s.std.Graph, tx, &createSpec{s: w.s, in: w.in, user: w.user, images: w.images})
	if err != nil {
		return deployment.Deployment{}, err
	}
	// The frontend is made after the row is read, in the record of the creation.
	return w.s.published(ctx, tx, errcode.Create, d)
}

func (createWrite) AuditTargets(d deployment.Deployment) []entity.RuntimeID {
	return []entity.RuntimeID{d.ID.Runtime()}
}

// createSpec is the row.EntityCreator of a deployment. Record writes the first state and the
// first desired state with the creator as the actor.
type createSpec struct {
	s    *Store
	in   deployment.CreateInput
	user entity.UserID
	// images are the preset images the references of the request were decided on.
	images presetImages
	// owned is set for the deployment a model deployment owns, nil for a general one.
	owned *ownedRevision
	// preset is the list of the preset, which Insert sets for Record.
	preset []deployment.ComponentFrontend
}

func (c *createSpec) Insert(ctx context.Context, tx pgx.Tx) (deployment.Deployment, error) {
	s, in, typ, op := c.s, c.in, deployment.Type(), errcode.Create
	st, err := c.settle(ctx, tx)
	if err != nil {
		return deployment.Deployment{}, err
	}
	id, err := s.q.CreateDeployment(ctx, tx, st.params)
	if err != nil {
		return deployment.Deployment{}, db.TranslateError(err, typ, op)
	}
	group, err := s.q.InsertSessionGroup(ctx, tx, sqlgen.InsertSessionGroupParams{ProjectID: in.ProjectID, OwnerID: c.user})
	if err != nil {
		return deployment.Deployment{}, db.TranslateError(err, typ, op)
	}
	primary, err := s.q.InsertPrimaryReplicaGroup(ctx, tx, sqlgen.InsertPrimaryReplicaGroupParams{DeploymentID: id, SessionGroupID: group})
	if err != nil {
		return deployment.Deployment{}, db.TranslateError(err, typ, op)
	}
	first, err := c.firstRevision(ctx, tx, id, st)
	if err != nil {
		return deployment.Deployment{}, err
	}
	rev, err := s.insertRevision(ctx, tx, op, first)
	if err != nil {
		return deployment.Deployment{}, err
	}
	if c.owned != nil {
		c.owned.values, c.owned.deploymentRevision = st.values, rev
	}
	err = s.q.SetDeploymentGroupAndRevision(ctx, tx, sqlgen.SetDeploymentGroupAndRevisionParams{
		ID: id, PrimaryReplicaGroupID: uuid.NullUUID{UUID: primary, Valid: true}, TargetRevisionID: uuid.NullUUID{UUID: rev, Valid: true},
	})
	if err != nil {
		return deployment.Deployment{}, db.TranslateError(err, typ, op)
	}
	for _, a := range in.AgentIDs {
		if _, err := s.q.InsertDeploymentAgent(ctx, tx, sqlgen.InsertDeploymentAgentParams{DeploymentID: id, AgentID: a}); err != nil {
			return deployment.Deployment{}, db.TranslateError(err, typ, op)
		}
	}
	got, err := s.q.GetDeployment(ctx, tx, id)
	if err != nil {
		return deployment.Deployment{}, db.TranslateError(err, typ, op)
	}
	d := toDeployment(got)
	c.preset = st.preset
	// The deployment has no frontend yet: Record makes it from the input.
	d.OpenToPublic, d.RoutePort = st.open, in.RoutePort
	return d, nil
}

// settledCreate is a creation after its checks: the deployment row, the values of its first
// revision, whether its ingress frontend is in the public group and the list of its preset.
type settledCreate struct {
	params sqlgen.CreateDeploymentParams
	values revisionValues
	open   bool
	// preset is the list of ingress frontends the preset gives, nil when the request says the
	// addresses or the preset specifies none.
	preset []deployment.ComponentFrontend
}

// settle runs the checks of a creation and returns what its rows hold. It writes nothing and
// holds the lock of the project.
func (c createSpec) settle(ctx context.Context, tx pgx.Tx) (settledCreate, error) {
	s, in, typ, op := c.s, c.in, deployment.Type(), errcode.Create
	var none settledCreate
	proj, found, err := db.Optional(s.q.LockProjectForDeployment(ctx, tx, in.ProjectID))
	switch {
	case err != nil:
		return none, db.TranslateError(err, typ, op)
	case !found:
		return none, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg("the project does not exist")
	case proj.State != projectStateReady:
		return none, errcode.NewEntity(typ, op, errcode.Conflict).WithMsg("the project is not ready")
	}
	active, found, err := db.Optional(s.q.ResourceGroupIsActive(ctx, tx, in.ResourceGroupID))
	switch {
	case err != nil:
		return none, db.TranslateError(err, typ, op)
	case !found:
		return none, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg("the resource group does not exist")
	case !active:
		return none, errcode.NewEntity(typ, op, errcode.Conflict).WithMsg("the resource group is not active")
	}
	if err := s.checkAgentsInGroup(ctx, tx, agentGroup{group: in.ResourceGroupID, agents: in.AgentIDs}); err != nil {
		return none, err
	}
	rv, err := s.resolveRevision(ctx, tx, revisionRequest{op: op, in: in.Revision, images: c.images, group: in.ResourceGroupID})
	if err != nil {
		return none, err
	}
	// The first revision is the target revision, so the resource group has its device model.
	if err := s.checkDeviceModelOfGroup(ctx, tx, op, sqlgen.DeviceModelOfResourceGroupParams{
		ResourceGroupID: in.ResourceGroupID, DeviceModelID: rv.deviceModel}); err != nil {
		return none, err
	}
	p, err := c.params(proj.DomainID, rv)
	if err != nil {
		return none, err
	}
	open := c.openToPublic()
	// The list of the request, then that of the recipe, then that of the preset.
	var listed []deployment.ComponentFrontend
	switch {
	case in.Frontends != nil:
	case in.RecipeFrontends != nil:
		listed = in.RecipeFrontends
	case in.OpenToPublic == nil:
		listed = rv.defaults.frontends
	}
	// The frontends of a list are checked where they are made.
	if c.owned == nil && in.Frontends == nil {
		first := deployment.RevisionPorts{Ports: in.Revision.Ports}
		route := deployment.RouteSettings{OpenToPublic: open, Port: in.RoutePort}
		if err := deployment.CheckRouteRequest(op, route, []deployment.RevisionPorts{first}); err != nil {
			return none, err
		}
		if err := deployment.CheckRouteProtocol(op, route, []deployment.RevisionPorts{first}); err != nil {
			return none, err
		}
	}
	return settledCreate{params: p, values: rv, open: open, preset: listed}, nil
}

// firstRevision is the first revision of the deployment dep. For the deployment of a model
// deployment it is the one that serves the model, under the id of the deployment.
func (c createSpec) firstRevision(ctx context.Context, tx pgx.Tx, dep entity.DeploymentID, st settledCreate) (newRevision, error) {
	s, in, op := c.s, c.in, errcode.Create
	first := newRevision{dep: dep, name: in.Name, group: in.ResourceGroupID, in: in.Revision, v: st.values, started: in.Started}
	if c.owned == nil {
		return first, nil
	}
	first.file = c.owned.file
	first, err := s.serveModel(ctx, tx, op, first)
	if err != nil {
		return newRevision{}, err
	}
	if in.Frontends != nil {
		return first, nil
	}
	route := deployment.RouteSettings{OpenToPublic: st.open, Port: in.RoutePort}
	served := []deployment.RevisionPorts{{Ports: first.in.Ports}}
	if err := deployment.CheckRouteRequest(op, route, served); err != nil {
		return newRevision{}, err
	}
	if err := deployment.CheckRouteProtocol(op, route, served); err != nil {
		return newRevision{}, err
	}
	return first, nil
}

// params builds the deployment row from the request, the preset and the defaults, in that
// order of precedence.
func (c createSpec) params(domain entity.DomainID, rv revisionValues) (sqlgen.CreateDeploymentParams, error) {
	in := c.in
	count := deployment.DefaultReplicaCount
	if rv.hasPreset {
		count = rv.defaults.replicaCount
	}
	if in.ReplicaCount != nil {
		count = *in.ReplicaCount
	}
	limit := deployment.DefaultRevisionHistoryLimit
	if rv.defaults.revisionHistoryLimit != nil {
		limit = *rv.defaults.revisionHistoryLimit
	}
	if in.RevisionHistoryLimit != nil {
		limit = *in.RevisionHistoryLimit
	}
	strategy, settings := deployment.StrategyRolling, []byte(emptySettings)
	if rv.hasPreset && rv.defaults.strategy != "" {
		strategy, settings = rv.defaults.strategy, rv.defaults.strategySettings
	}
	if in.Strategy != nil {
		strategy, settings = *in.Strategy, []byte(emptySettings)
	}
	if len(in.StrategySettings) > 0 && string(in.StrategySettings) != "null" {
		settings = in.StrategySettings
	}
	if len(settings) == 0 {
		settings = []byte(emptySettings)
	}
	if err := deployment.CheckStrategy(errcode.Create, strategy, settings); err != nil {
		return sqlgen.CreateDeploymentParams{}, err
	}
	tags := in.Tags
	if tags == nil {
		tags = []string{}
	}
	user := c.user
	return sqlgen.CreateDeploymentParams{
		Name: in.Name, DomainID: domain, ProjectID: in.ProjectID, ResourceGroupID: in.ResourceGroupID, CreatorID: &user,
		OwnerID: c.user, Tags: tags, ReplicaCount: count, Strategy: strategy,
		StrategySettings: json.RawMessage(settings), RevisionHistoryLimit: limit, ManagedBy: c.managedBy(),
	}, nil
}

// openToPublic is the public setting of the request. A list of frontends says which addresses
// there are, so it is not read then.
func (c createSpec) openToPublic() bool {
	return c.in.Frontends == nil && c.in.OpenToPublic != nil && *c.in.OpenToPublic
}

// managedBy names the entity that owns the deployment.
func (c createSpec) managedBy() pgtype.Text {
	if c.owned == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: string(deployment.ManagerModelDeployment), Valid: true}
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, d deployment.Deployment) error {
	if err := c.s.history.RecordState(ctx, tx, history.StateChange{Target: d.ID.Runtime(), To: lifecycle.State(d.State)}); err != nil {
		return err
	}
	change := history.DesiredStateChange{Target: d.ID.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredState(d.DesiredState)}
	if err := c.s.history.RecordDesiredState(ctx, tx, change); err != nil {
		return err
	}
	return c.attachFrontend(ctx, tx, d)
}

// attachFrontend makes the frontends of the new deployment. It runs in Record: a backend refers
// to the graph node of the deployment, which is there after Insert.
func (c createSpec) attachFrontend(ctx context.Context, tx pgx.Tx, d deployment.Deployment) error {
	cur, err := c.s.q.LockDeploymentForRevision(ctx, tx, d.ID)
	if err != nil {
		return db.TranslateError(err, deployment.Type(), errcode.Create)
	}
	serving, err := c.s.revisionPorts(ctx, tx, errcode.Create, cur.TargetRevisionID)
	if err != nil {
		return err
	}
	if c.in.Frontends != nil {
		return c.s.createListed(ctx, tx, listedFrontends{dep: d.ID, items: c.in.Frontends, serving: serving})
	}
	if c.preset != nil {
		return c.createFromPreset(ctx, tx, d, serving)
	}
	return c.s.createFrontend(ctx, tx, routeOf{dep: d.ID, open: d.OpenToPublic, port: d.RoutePort}, serving)
}

// createFromPreset makes the frontends the recipe or the preset of the revision lists.
func (c createSpec) createFromPreset(ctx context.Context, tx pgx.Tx, d deployment.Deployment, serving []deployment.RevisionPorts) error {
	field := presetRefusalPath
	if c.in.RecipeFrontends != nil {
		field = recipeRefusalPath
	}
	listed, err := c.s.presetFrontends(ctx, tx, presetList{
		items: c.preset, routePort: c.in.RoutePort, serving: serving, field: field,
		use: ingressclaim.Use{Domain: d.DomainID.UUID(), Project: d.ProjectID.UUID()},
	})
	if err != nil {
		return err
	}
	items := make([]deployment.FrontendInput, len(listed))
	for i, f := range listed {
		items[i] = deployment.FrontendInput{GroupID: f.GroupID}
		if f.TargetPort != nil {
			items[i].TargetPort = int(*f.TargetPort)
		}
	}
	return c.s.createListed(ctx, tx, listedFrontends{dep: d.ID, items: items, serving: serving, wholePath: field})
}

func (createSpec) Target(d deployment.Deployment) entity.RuntimeID { return d.ID.Runtime() }

func (c createSpec) CreatedIn(deployment.Deployment) []entity.RuntimeID {
	return []entity.RuntimeID{c.in.ProjectID.Runtime(), c.user.Runtime()}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// agentGroup is a resource group and the agents a deployment of it links.
type agentGroup struct {
	group  entity.ResourceGroupID
	agents []entity.AgentID
}

// checkAgentsInGroup refuses an agent that is not in the resource group of the deployment.
func (s *Store) checkAgentsInGroup(ctx context.Context, tx pgx.Tx, in agentGroup) error {
	group, agents, op := in.group, in.agents, errcode.Create
	if len(agents) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(agents))
	for i, a := range agents {
		ids[i] = a.UUID()
	}
	bad, err := s.q.AgentsOutsideResourceGroup(ctx, tx, sqlgen.AgentsOutsideResourceGroupParams{Ids: ids, ResourceGroupID: group})
	if err != nil {
		return db.TranslateError(err, deployment.Type(), op)
	}
	if len(bad) > 0 {
		return errcode.NewEntity(deployment.Type(), op, errcode.InvalidInput).WithMsg("an agent is not in the resource group of the deployment")
	}
	if existing, err := s.q.CountAgents(ctx, tx, ids); err != nil {
		return db.TranslateError(err, deployment.Type(), op)
	} else if int(existing) != len(ids) {
		return errcode.NewEntity(deployment.Type(), op, errcode.InvalidInput).WithMsg("an agent does not exist")
	}
	return nil
}
