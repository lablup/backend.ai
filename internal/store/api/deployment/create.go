package deploymentstore

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

const (
	projectStateReady = "ready"
	emptySettings     = "{}"
)

// Create makes a deployment with its permission graph node in the project, its session
// group, its primary replica group (the whole traffic, no revision) and its first revision,
// which is the target revision. The gate is the CREATE of deployments in the project, with the
// READ of the image and of each folder the revision names and of each agent linked. The
// acting user is the creator and the owner. After the commit it wakes the worker, which
// deploys the target revision.
//
// A request that names a model makes a model deployment with the deployment of the same id, as
// CreateModel does and with its gate, and returns the deployment. file is what the read of
// ModelFileRequest gave; a request with no model takes none.
func (s *Store) Create(ctx context.Context, in deployment.CreateInput, file deployment.ModelFile) (deployment.Deployment, error) {
	model := in.Revision.NamesModel()
	validate := in.Validate
	if model {
		validate = in.ValidateModel
	}
	if err := validate(); err != nil {
		return deployment.Deployment{}, err
	}
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return deployment.Deployment{}, errcode.NewEntity(deployment.Type(), errcode.Create, errcode.Unauthorized).WithMsg("no acting user")
	}
	images, err := s.presetImages(ctx, errcode.Create, in.Revision)
	if err != nil {
		return deployment.Deployment{}, err
	}
	base := createWrite{s: s, in: in, user: actor.ID, images: images}
	var d deployment.Deployment
	if model {
		d, err = pipeline.Write(ctx, s.std.Pipeline, createServingWrite{model: createModelWrite{base: base, file: file}})
	} else {
		d, err = pipeline.Write(ctx, s.std.Pipeline, base)
	}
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

// References are the READ of the image and the folders of the revision and of each agent.
func (w createWrite) References() []rbac.Requirement {
	refs := revisionReferences(errcode.Create, w.in.Revision, w.images)
	refs = append(refs, recipeReferences(errcode.Create, w.in.Started)...)
	for _, id := range w.in.AgentIDs {
		refs = append(refs, rbac.SingleRequirement{Op: deployment.ReadAgentOperation(errcode.Create), ID: id.Runtime()})
	}
	return refs
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.Deployment, error) {
	if err := w.s.lockStartRecipe(ctx, tx, errcode.Create, w.in.Started); err != nil {
		return deployment.Deployment{}, err
	}
	return row.Create(ctx, w.s.std.Graph, tx, createSpec{s: w.s, in: w.in, user: w.user, images: w.images})
}

func (createWrite) AuditTargets(d deployment.Deployment) []entity.RuntimeID {
	return []entity.RuntimeID{d.ID.Runtime()}
}

// createServingWrite is the write of Create for a request that names a model: createModelWrite
// that returns the deployment.
type createServingWrite struct {
	model createModelWrite
}

func (w createServingWrite) Requirement() rbac.Requirement { return w.model.Requirement() }

func (w createServingWrite) References() []rbac.Requirement { return w.model.References() }

func (w createServingWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.Deployment, error) {
	made, err := w.model.create(ctx, tx)
	return made.deployment, err
}

// AuditTargets names the model deployment, whose id is the one of the deployment.
func (createServingWrite) AuditTargets(d deployment.Deployment) []entity.RuntimeID {
	return []entity.RuntimeID{entity.NewID[modeldeployment.Kind](d.ID.UUID()).Runtime()}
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
	// component is set for a component of a deployment group.
	component bool
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (deployment.Deployment, error) {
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
	return toDeployment(got), nil
}

// settledCreate is a creation after its checks: the deployment row and the values of its first
// revision.
type settledCreate struct {
	params sqlgen.CreateDeploymentParams
	values revisionValues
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
	rv, err := s.resolveRevision(ctx, tx, revisionRequest{
		op: op, in: in.Revision, images: c.images, group: in.ResourceGroupID, convertGPU: c.owned == nil && !c.component,
	})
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
	if c.owned == nil {
		first := deployment.RevisionPorts{Ports: in.Revision.Ports}
		route := deployment.RouteSettings{OpenToPublic: p.OpenToPublic, Port: in.RoutePort}
		if err := deployment.CheckRouteRequest(op, route, []deployment.RevisionPorts{first}); err != nil {
			return none, err
		}
	}
	return settledCreate{params: p, values: rv}, nil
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
	route := deployment.RouteSettings{OpenToPublic: st.params.OpenToPublic, Port: in.RoutePort}
	if err := deployment.CheckRouteRequest(op, route, []deployment.RevisionPorts{{Ports: first.in.Ports}}); err != nil {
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
	open := false
	if rv.defaults.openToPublic != nil {
		open = *rv.defaults.openToPublic
	}
	if in.OpenToPublic != nil {
		open = *in.OpenToPublic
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
	var routePort pgtype.Int4
	if in.RoutePort != nil {
		routePort = int4(*in.RoutePort)
	}
	return sqlgen.CreateDeploymentParams{
		Name: in.Name, DomainID: domain, ProjectID: in.ProjectID, ResourceGroupID: in.ResourceGroupID, CreatorID: &user,
		OwnerID: c.user, Tags: tags, ReplicaCount: count, OpenToPublic: open, RoutePort: routePort, Strategy: strategy,
		StrategySettings: json.RawMessage(settings), RevisionHistoryLimit: limit, ManagedBy: c.managedBy(),
	}, nil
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
	return c.s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{Target: d.ID.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredState(d.DesiredState)})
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
