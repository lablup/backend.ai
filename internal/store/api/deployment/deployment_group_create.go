package deploymentstore

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// CreateDeploymentGroup makes a group with its permission graph node in the project, and its
// components waiting with their settled values. It makes no deployment: the worker does. The
// gate is the CREATE of deployment groups in the project, with the CREATE of each component
// kind in it and the references of the creation of each component. files holds, by component
// name, the model definition file read for DeploymentGroupFileRequests.
func (s *Store) CreateDeploymentGroup(ctx context.Context, in deployment.CreateDeploymentGroupInput, files map[string]deployment.ModelFile) (deployment.DeploymentGroup, error) {
	var none deployment.DeploymentGroup
	if err := in.Validate(); err != nil {
		return none, err
	}
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errcode.NewEntity(deploymentgroup.Kind{}.Type(), errcode.Create, errcode.Unauthorized).WithMsg("no acting user")
	}
	images, err := s.presetImages(ctx, errcode.Create, componentRevisions(in.Components)...)
	if err != nil {
		return none, err
	}
	g, err := pipeline.Write(ctx, s.std.Pipeline, createDeploymentGroupWrite{s: s, in: in, images: images, files: files, user: actor.ID})
	if err != nil {
		return none, err
	}
	s.std.Wakeup.Notify(deploymentgroup.Kind{}.Type())
	return g, nil
}

type createDeploymentGroupWrite struct {
	s  *Store
	in deployment.CreateDeploymentGroupInput
	// images are the preset images of the components.
	images presetImages
	files  map[string]deployment.ModelFile
	user   entity.UserID
}

// componentRevisions are the revisions of the components.
func componentRevisions(components []deployment.DeploymentGroupComponentInput) []deployment.RevisionInput {
	out := make([]deployment.RevisionInput, len(components))
	for i, c := range components {
		out[i] = c.Create.Revision
	}
	return out
}

func (w createDeploymentGroupWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: deployment.CreateDeploymentGroupOperation(), Scopes: []entity.RuntimeID{w.in.ProjectID.Runtime()}}
}

func (w createDeploymentGroupWrite) References() []rbac.Requirement {
	return componentReferences(w.in.ProjectID, w.in.Components, w.images)
}

// componentReferences are the CREATE of each component kind in the project and the references
// of the creation of each component.
func componentReferences(project entity.ProjectID, components []deployment.DeploymentGroupComponentInput, images presetImages) []rbac.Requirement {
	var refs []rbac.Requirement
	var kinds []deployment.DeploymentGroupComponentKind
	for _, c := range components {
		if !slices.Contains(kinds, c.Kind) {
			kinds = append(kinds, c.Kind)
			refs = append(refs, rbac.ScopeRequirement{Op: deployment.ComponentCreateOperation(c.Kind), Scopes: []entity.RuntimeID{project.Runtime()}})
		}
		refs = append(refs, createWrite{in: c.Create, images: images}.References()...)
	}
	return refs
}

func (w createDeploymentGroupWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.DeploymentGroup, error) {
	return row.Create(ctx, w.s.std.Graph, tx, deploymentGroupCreator(w))
}

func (createDeploymentGroupWrite) AuditTargets(g deployment.DeploymentGroup) []entity.RuntimeID {
	return []entity.RuntimeID{g.ID.Runtime()}
}

// lockDeviceModels locks the device models of the revisions in the order of their ids, as a
// merge locks them, so that the two do not deadlock. One that does not exist is refused by the
// checks of its revision.
func (s *Store) lockDeviceModels(ctx context.Context, tx pgx.Tx, revisions []deployment.RevisionInput) error {
	var models []devicemodelentity.DeviceModelID
	for _, r := range revisions {
		if r.DeviceModelID != nil {
			models = append(models, *r.DeviceModelID)
		}
	}
	slices.SortFunc(models, func(a, b devicemodelentity.DeviceModelID) int {
		x, y := a.UUID(), b.UUID()
		return bytes.Compare(x[:], y[:])
	})
	for _, id := range models {
		if _, err := s.q.LockDeviceModel(ctx, tx, id); err != nil {
			return db.TranslateError(err, deploymentgroup.Kind{}.Type(), errcode.Create)
		}
	}
	return nil
}

// deploymentGroupCreator is the row.EntityCreator of a group with its components.
type deploymentGroupCreator createDeploymentGroupWrite

func (c deploymentGroupCreator) Insert(ctx context.Context, tx pgx.Tx) (deployment.DeploymentGroup, error) {
	var none deployment.DeploymentGroup
	s, in, typ, op := c.s, c.in, deploymentgroup.Kind{}.Type(), errcode.Create
	settled := make([]settledComponent, len(in.Components))
	ports := map[string][]deployment.Port{}
	if err := s.lockDeviceModels(ctx, tx, componentRevisions(in.Components)); err != nil {
		return none, err
	}
	for i, component := range in.Components {
		got, err := s.settleComponent(ctx, tx, componentRequest{
			in: component, user: c.user, images: c.images, file: c.files[component.Name], path: deployment.ComponentPath(i)})
		if err != nil {
			return none, err
		}
		settled[i], ports[component.Name] = got, got.spec.Revision.Ports
	}
	for _, component := range in.Components {
		for _, on := range component.DependsOn {
			if err := deployment.CheckDependencyPorts(op, on, ports[on]); err != nil {
				return none, err
			}
		}
	}
	timeout := deployment.DefaultDependencyTimeoutSeconds
	if in.DependencyTimeoutSeconds != nil {
		timeout = *in.DependencyTimeoutSeconds
	}
	user := c.user
	group, err := s.q.InsertDeploymentGroup(ctx, tx, sqlgen.InsertDeploymentGroupParams{
		ProjectID: in.ProjectID, OwnerID: user, CreatorID: &user, Name: in.Name, DependencyTimeoutSeconds: timeout,
	})
	if err != nil {
		return none, db.TranslateError(err, typ, op)
	}
	ids := map[string]uuid.UUID{}
	for _, component := range settled {
		id, err := s.insertComponent(ctx, tx, group.ID, component)
		if err != nil {
			return none, err
		}
		ids[component.in.Name] = id
	}
	for _, component := range in.Components {
		for _, on := range component.DependsOn {
			err := s.q.InsertDeploymentGroupDependency(ctx, tx, sqlgen.InsertDeploymentGroupDependencyParams{
				ComponentID: ids[component.Name], DependsOnComponentID: ids[on],
			})
			if err != nil {
				return none, db.TranslateError(err, typ, op)
			}
		}
	}
	return deploymentGroupRows{s: s}.Read(ctx, tx, group.ID, op)
}

func (c deploymentGroupCreator) Record(ctx context.Context, tx pgx.Tx, g deployment.DeploymentGroup) error {
	if err := c.s.history.RecordState(ctx, tx, history.StateChange{Target: g.ID.Runtime(), To: lifecycle.State(g.State)}); err != nil {
		return err
	}
	return c.s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{Target: g.ID.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredState(g.DesiredState)})
}

func (deploymentGroupCreator) Target(g deployment.DeploymentGroup) entity.RuntimeID {
	return g.ID.Runtime()
}

func (c deploymentGroupCreator) CreatedIn(deployment.DeploymentGroup) []entity.RuntimeID {
	return []entity.RuntimeID{c.in.ProjectID.Runtime(), c.user.Runtime()}
}

func (deploymentGroupCreator) Preconditions() []row.Precondition { return nil }

// componentRequest is a component to settle: the request, the user that owns its deployment and
// the model definition file of a model deployment.
type componentRequest struct {
	in     deployment.DeploymentGroupComponentInput
	user   entity.UserID
	images presetImages
	file   deployment.ModelFile
	// path is the field path prefix of the refusals of the component.
	path string
}

// settledComponent is a component after its checks, with the id its deployment will have.
type settledComponent struct {
	in   deployment.DeploymentGroupComponentInput
	id   entity.DeploymentID
	spec deployment.DeploymentGroupSpec
}

// settleComponent runs the checks of the creation of the kind of the component, as Create and
// CreateModel run them, and returns the values their rows would hold.
func (s *Store) settleComponent(ctx context.Context, tx pgx.Tx, r componentRequest) (settledComponent, error) {
	var none settledComponent
	typ, op := deployment.Type(), errcode.Create
	c := createSpec{s: s, in: r.in.Create, user: r.user, images: r.images}
	model := r.in.Kind == deployment.ComponentModelDeployment
	if model {
		c.owned = &ownedRevision{file: r.file}
	}
	st, err := c.settle(ctx, tx)
	if err != nil {
		return none, err
	}
	raw, err := uuid.NewV7()
	if err != nil {
		return none, errcode.NewEntity(typ, op, errcode.Internal).WithMsg("no deployment id")
	}
	id := entity.NewID[entity.DeploymentKind](raw)
	first, err := c.firstRevision(ctx, tx, id, st)
	if err != nil {
		return none, err
	}
	frontends, err := s.componentFrontends(ctx, tx, componentAddresses{
		path: r.path, kind: r.in.Kind, listed: r.in.Create.Frontends, preset: st.preset, ports: deployment.RevisionPorts{Ports: first.in.Ports},
		use: ingressclaim.Use{Domain: st.params.DomainID.UUID(), Project: st.params.ProjectID.UUID()},
	})
	if err != nil {
		return none, err
	}
	// Before the completion: the names of a profile are not refused.
	for _, env := range []json.RawMessage{first.v.environ, st.values.environ} {
		if err := deployment.CheckComponentEnviron(op, env); err != nil {
			return none, err
		}
	}
	first, err = s.completeRevision(ctx, tx, completionRequest{op: op, nr: first, targets: c.targets(st)})
	if err != nil {
		return none, err
	}
	if err := s.checkFolders(ctx, tx, op, first.in); err != nil {
		return none, err
	}
	for _, sl := range first.v.slots {
		if _, err := slotNumeric(typ, op, sl.Quantity); err != nil {
			return none, err
		}
	}
	spec := deployment.DeploymentGroupSpec{
		Version: deployment.DeploymentGroupSpecVersion, Deployment: deploymentSpec(st, r.in.Create),
		Revision: revisionSpec(first),
	}
	spec.Deployment.Frontends = frontends
	if model {
		rev, err := modelRevisionSpec(r.in.Create.Revision, st.values)
		if err != nil {
			return none, err
		}
		spec.ModelRevision = &rev
	}
	return settledComponent{in: r.in, id: id, spec: spec}, nil
}

func (s *Store) insertComponent(ctx context.Context, tx pgx.Tx, group deploymentgroup.DeploymentGroupID, c settledComponent) (uuid.UUID, error) {
	typ, op := deploymentgroup.Kind{}.Type(), errcode.Create
	spec, err := json.Marshal(c.spec)
	if err != nil {
		return uuid.Nil, errcode.NewEntity(typ, op, errcode.Internal).WithMsg("the component cannot be stored")
	}
	id, err := s.q.InsertDeploymentGroupComponent(ctx, tx, sqlgen.InsertDeploymentGroupComponentParams{
		DeploymentGroupID: group, Name: c.in.Name, Kind: string(c.in.Kind), DeploymentID: c.id, Spec: spec,
	})
	if err != nil {
		return uuid.Nil, db.TranslateError(err, typ, op)
	}
	return id, nil
}

func deploymentSpec(st settledCreate, in deployment.CreateInput) deployment.DeploymentGroupDeploymentSpec {
	p := st.params
	out := deployment.DeploymentGroupDeploymentSpec{
		Name: p.Name, DomainID: p.DomainID, ProjectID: p.ProjectID, ResourceGroupID: p.ResourceGroupID, CreatorID: p.CreatorID,
		OwnerID: p.OwnerID, Tags: p.Tags, ReplicaCount: p.ReplicaCount, Strategy: p.Strategy,
		StrategySettings: p.StrategySettings, RevisionHistoryLimit: p.RevisionHistoryLimit, AgentIDs: in.AgentIDs,
	}
	if p.ManagedBy.Valid {
		out.ManagedBy = managerOf(&p.ManagedBy.String)
	}
	return out
}

// revisionSpec is what insertRevision writes for the revision. A deployment revision holds no
// model value: the model mount of its spec is the default one.
func revisionSpec(nr newRevision) deployment.DeploymentGroupRevisionSpec {
	p := revisionParams(nr)
	out := deployment.DeploymentGroupRevisionSpec{
		ImageID: p.ImageID, ClusterMode: deployment.ClusterMode(p.ClusterMode), ClusterSize: p.ClusterSize,
		ResourceOpts: p.ResourceOpts, Slots: nr.v.slots, Environ: p.Environ,
		ModelMount:     deployment.ModelMount{Destination: deployment.DefaultModelMountDestination, Permission: deployment.MountReadOnly},
		Mounts:         specMounts(nr.in.Mounts),
		StartupCommand: textPtr(p.StartupCommand), BootstrapScript: textPtr(p.BootstrapScript),
		CallbackURL: textPtr(p.CallbackUrl), TerminationGracePeriod: p.TerminationGracePeriod,
		Ports: nr.in.Ports, MetricsEndpoint: nr.in.MetricsEndpoint, DeviceModelID: p.DeviceModelID, CudaDevices: p.CudaDevices,
		Content: nr.content,
	}
	if h := nr.in.HealthCheck; h != nil {
		check := h.Resolve()
		out.HealthCheck = &check
	}
	return out
}

// modelRevisionSpec is what insertModelRevision writes for the first model revision.
func modelRevisionSpec(in deployment.RevisionInput, v revisionValues) (deployment.DeploymentGroupRevisionSpec, error) {
	p, err := modelRevisionParams(modelRevisionRow{op: errcode.Create, in: in, values: v})
	if err != nil {
		return deployment.DeploymentGroupRevisionSpec{}, err
	}
	return deployment.DeploymentGroupRevisionSpec{
		ImageID: p.ImageID, ClusterMode: deployment.ClusterMode(p.ClusterMode), ClusterSize: p.ClusterSize,
		ResourceOpts: p.ResourceOpts, Slots: v.slots, Environ: p.Environ, RuntimeVariantID: p.RuntimeVariantID,
		PresetValues: v.presets, RevisionPresetID: p.RevisionPresetID, DeviceModelID: p.DeviceModelID, CudaDevices: p.CudaDevices,
		ModelMount: deployment.ModelMount{
			VFolderID: p.ModelVfolderID, Destination: p.ModelMountDestination, Subpath: textPtr(p.ModelMountSubpath),
			Permission: p.ModelMountPermission, DefinitionPath: textPtr(p.ModelDefinitionPath),
		},
		ModelDefinitionOverride: p.ModelDefinitionOverride, Mounts: specMounts(in.Mounts),
	}, nil
}

func specMounts(in []deployment.MountInput) []deployment.RevisionMount {
	out := make([]deployment.RevisionMount, len(in))
	for i, m := range in {
		folder := m.VFolderID
		out[i] = deployment.RevisionMount{VFolderID: &folder, Destination: m.Destination, Permission: mountPermission(m.Permission), Subpath: m.Subpath}
	}
	return out
}

// slotNumeric is the quantity of a slot as the database takes it.
func slotNumeric(typ entity.Type, op errcode.Operation, quantity string) (pgtype.Numeric, error) {
	var q pgtype.Numeric
	if err := q.Scan(quantity); err != nil {
		return q, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg("a slot quantity is a number")
	}
	return q, nil
}

// DeploymentGroupFileRequests returns, by component name, what the read of the model definition
// file of each model deployment component needs, with the gate and the references of
// CreateDeploymentGroup. It makes no external call and records no audit entry.
func (s *Store) DeploymentGroupFileRequests(ctx context.Context, in deployment.CreateDeploymentGroupInput) (map[string]deployment.ModelFileRequest, error) {
	images, err := s.presetImages(ctx, errcode.Create, componentRevisions(in.Components)...)
	if err != nil {
		return nil, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, deploymentGroupFileRead{create: createDeploymentGroupWrite{s: s, in: in, images: images}})
}

type deploymentGroupFileRead struct{ create createDeploymentGroupWrite }

func (r deploymentGroupFileRead) Requirement() rbac.Requirement { return r.create.Requirement() }

func (r deploymentGroupFileRead) References() []rbac.Requirement { return r.create.References() }

func (deploymentGroupFileRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r deploymentGroupFileRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (map[string]deployment.ModelFileRequest, error) {
	out := map[string]deployment.ModelFileRequest{}
	for _, c := range r.create.in.Components {
		if c.Kind != deployment.ComponentModelDeployment {
			continue
		}
		req, err := r.create.s.modelFileOf(ctx, tx, errcode.Create, c.Create.Revision)
		if err != nil {
			return nil, err
		}
		out[c.Name] = req
	}
	return out, nil
}
