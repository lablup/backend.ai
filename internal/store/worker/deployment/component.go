package workerdeployment

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
	"github.com/lablup/backend.ai/internal/store/common/row"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// ComponentDeployments makes and ends the deployments of the components of the deployment
// groups in the transaction of the caller (`workerdeploymentgroup.Deployments`). It writes the
// rows the creation of the API server writes, from the values that creation settled; no
// permission is checked again. Both write the same columns, which the tests compare.
type ComponentDeployments struct {
	q       *sqlgen.Queries
	graph   *graph.Writer
	history *history.Writer
	// claim writes the ingress frontend of a deployment and defaults reads the default groups.
	claim    *ingressclaim.Writer
	defaults *ingressuse.Writer
}

// NewComponentDeployments returns the creation and termination of component deployments.
func NewComponentDeployments() (*ComponentDeployments, error) {
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, err
	}
	return &ComponentDeployments{q: sqlgen.New(), graph: graph.New(), history: history.New(), claim: claim, defaults: ingressuse.New()}, nil
}

// Create makes the deployment id from spec. A non-empty reason is a refusal that wrote
// nothing.
func (c *ComponentDeployments) Create(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, spec deployment.DeploymentGroupSpec) (string, error) {
	reason, err := c.refusal(ctx, tx, spec)
	if err != nil || reason != "" {
		return reason, err
	}
	planned, err := c.frontends(ctx, tx, spec)
	if err != nil || planned.refusal != "" {
		return planned.refusal, err
	}
	w := &componentDeployment{c: c, id: id, spec: spec, frontends: planned.items}
	if _, err := row.Create(ctx, c.graph, tx, w); err != nil {
		return "", fmt.Errorf("create the deployment %s: %w", id, err)
	}
	if spec.ModelRevision == nil {
		return "", nil
	}
	if _, err := (componentModel{w}).Insert(ctx, tx); err != nil {
		return "", fmt.Errorf("create the model deployment %s: %w", id, err)
	}
	return "", nil
}

// Terminate requests the termination of the deployment and releases its ingress frontends. One whose termination is requested or
// that does not exist stays as it is.
func (c *ComponentDeployments) Terminate(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) error {
	n, err := c.q.TerminateComponentDeployment(ctx, tx, id)
	if err != nil {
		return fmt.Errorf("request the termination of the deployment %s: %w", id, err)
	}
	if n == 0 {
		return nil
	}
	released, err := c.claim.ReleaseTarget(ctx, tx, id.Runtime())
	if err != nil {
		return fmt.Errorf("release the addresses of the deployment %s: %w", id, err)
	}
	if err := ingressclaim.RecordRelease(ctx, tx, c.history, released); err != nil {
		return fmt.Errorf("record the release of the addresses of the deployment %s: %w", id, err)
	}
	return c.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: id.Runtime(), From: lifecycle.DesiredState(deployment.DesiredReady), To: lifecycle.DesiredState(deployment.DesiredTerminated)})
}

// refusal checks what may have gone away or become unusable since the values were stored.
func (c *ComponentDeployments) refusal(ctx context.Context, tx pgx.Tx, spec deployment.DeploymentGroupSpec) (string, error) {
	d, r := spec.Deployment, spec.Revision
	state, err := c.q.ComponentProject(ctx, tx, d.ProjectID)
	if err != nil {
		return "", fmt.Errorf("read the project: %w", err)
	}
	if state != "ready" {
		return "the project is not ready", nil
	}
	if r.ImageID == nil {
		return "the image does not exist", nil
	}
	folders := []uuid.UUID{}
	revisions := []deployment.DeploymentGroupRevisionSpec{r}
	if spec.ModelRevision != nil {
		revisions = append(revisions, *spec.ModelRevision)
	}
	for _, rev := range revisions {
		ids := []*entity.VFolderID{rev.ModelMount.VFolderID}
		for _, m := range rev.Mounts {
			ids = append(ids, m.VFolderID)
		}
		for _, f := range ids {
			if f != nil && !slices.Contains(folders, f.UUID()) {
				folders = append(folders, f.UUID())
			}
		}
	}
	agents := make([]uuid.UUID, len(d.AgentIDs))
	for i, a := range d.AgentIDs {
		agents[i] = a.UUID()
	}
	ok, err := c.q.ComponentTargetsUsable(ctx, tx, sqlgen.ComponentTargetsUsableParams{
		ResourceGroupID: d.ResourceGroupID, ImageID: *r.ImageID, FolderIds: folders, AgentIds: agents})
	switch {
	case err != nil:
		return "", fmt.Errorf("check the targets of the deployment: %w", err)
	case !ok.ResourceGroup:
		return "the resource group does not exist or is not active", nil
	case !ok.Image:
		return "the image does not exist or is not ready", nil
	case !ok.Folders:
		return "a folder of the revision does not exist or is not ready", nil
	case !ok.Agents:
		return "an agent does not exist or is not in the resource group", nil
	}
	return "", nil
}

// plannedFrontends are the ingress frontends a deployment is made with, or why it is refused.
type plannedFrontends struct {
	items   []deployment.ComponentFrontend
	refusal string
}

// frontends plans the ingress frontends of the deployment of spec, in the order of their group
// ids, the order their groups are locked. A refusal is decided before the deployment is written,
// which a refusal of the claim would be too late for.
func (c *ComponentDeployments) frontends(ctx context.Context, tx pgx.Tx, spec deployment.DeploymentGroupSpec) (plannedFrontends, error) {
	d := spec.Deployment
	ports := deployment.RevisionPorts{Ports: spec.Revision.Ports}
	wanted := d.Frontends
	if wanted == nil {
		if !ports.Addressable(nil) {
			return plannedFrontends{}, nil
		}
		id, found, err := c.defaults.Default(ctx, tx, string(ingressgatewaygroup.PurposeAuthenticated))
		switch {
		case err != nil:
			return plannedFrontends{}, fmt.Errorf("read the default ingress gateway group: %w", err)
		case !found:
			return plannedFrontends{refusal: "there is no default ingress gateway group"}, nil
		}
		wanted = []deployment.ComponentFrontend{{GroupID: entity.NewID[ingressgatewaygroupentity.Kind](id)}}
	}
	for _, f := range wanted {
		if p := f.TargetPort; p != nil && !ports.Has(*p) {
			return plannedFrontends{refusal: "a port of an ingress frontend is not a port of the revision"}, nil
		}
		if !ports.Addressable(f.TargetPort) {
			return plannedFrontends{refusal: "a port of an ingress frontend is not HTTP"}, nil
		}
		allowed, err := c.claim.Allowed(ctx, tx, ingressclaim.Use{Group: f.GroupID.Runtime(), Domain: d.DomainID.UUID(), Project: d.ProjectID.UUID()})
		if err != nil {
			return plannedFrontends{}, fmt.Errorf("read the use of the ingress gateway group: %w", err)
		}
		if !allowed {
			return plannedFrontends{refusal: "the domain and the project do not both allow an ingress gateway group"}, nil
		}
	}
	out := slices.Clone(wanted)
	slices.SortStableFunc(out, func(a, b deployment.ComponentFrontend) int {
		x, y := a.GroupID.UUID(), b.GroupID.UUID()
		return bytes.Compare(x[:], y[:])
	})
	return plannedFrontends{items: out}, nil
}

// createFrontends makes the ingress frontends of the deployment.
func (w *componentDeployment) createFrontends(ctx context.Context, tx pgx.Tx) error {
	made := &ingressclaim.NewIngresses{}
	for _, f := range w.frontends {
		in := ingressclaim.Input{Target: w.id.Runtime(), Group: f.GroupID.Runtime(), Protocol: ingressclaim.ProtocolHTTP, Made: made}
		if p := f.TargetPort; p != nil {
			port := int(*p)
			in.TargetPort = &port
		}
		if _, err := w.c.claim.Create(ctx, tx, in); err != nil {
			return err
		}
	}
	return nil
}

// componentDeployment is the row.EntityCreator of the deployment of a component.
type componentDeployment struct {
	c    *ComponentDeployments
	id   entity.DeploymentID
	spec deployment.DeploymentGroupSpec
	// frontends are the ingress frontends to make.
	frontends []deployment.ComponentFrontend
	// revision is the deployment revision Insert made.
	revision uuid.UUID
}

func (w *componentDeployment) Insert(ctx context.Context, tx pgx.Tx) (entity.DeploymentID, error) {
	q, d := w.c.q, w.spec.Deployment
	params := sqlgen.InsertComponentDeploymentParams{
		ID: w.id, Name: d.Name, DomainID: d.DomainID, ProjectID: d.ProjectID, ResourceGroupID: d.ResourceGroupID,
		CreatorID: d.CreatorID, OwnerID: d.OwnerID, Tags: d.Tags, ReplicaCount: d.ReplicaCount,
		Strategy: d.Strategy, StrategySettings: d.StrategySettings,
		RevisionHistoryLimit: d.RevisionHistoryLimit,
	}
	if params.Tags == nil {
		params.Tags = []string{}
	}
	if d.ManagedBy != nil {
		params.ManagedBy = pgtype.Text{String: string(*d.ManagedBy), Valid: true}
	}
	if err := q.InsertComponentDeployment(ctx, tx, params); err != nil {
		return w.id, fmt.Errorf("write the deployment: %w", err)
	}
	sessions, err := q.InsertComponentSessionGroup(ctx, tx, sqlgen.InsertComponentSessionGroupParams{ProjectID: d.ProjectID, OwnerID: d.OwnerID})
	if err != nil {
		return w.id, fmt.Errorf("write the session group: %w", err)
	}
	group, err := q.InsertComponentReplicaGroup(ctx, tx, sqlgen.InsertComponentReplicaGroupParams{DeploymentID: w.id, SessionGroupID: &sessions})
	if err != nil {
		return w.id, fmt.Errorf("write the replica group: %w", err)
	}
	if err := w.insertRevision(ctx, tx); err != nil {
		return w.id, err
	}
	err = q.SetComponentGroupAndRevision(ctx, tx, sqlgen.SetComponentGroupAndRevisionParams{
		ID: w.id, PrimaryReplicaGroupID: uuid.NullUUID{UUID: group, Valid: true}, TargetRevisionID: uuid.NullUUID{UUID: w.revision, Valid: true}})
	if err != nil {
		return w.id, fmt.Errorf("set the replica group of the deployment: %w", err)
	}
	for _, a := range d.AgentIDs {
		if err := q.InsertComponentAgent(ctx, tx, sqlgen.InsertComponentAgentParams{DeploymentID: w.id, AgentID: a}); err != nil {
			return w.id, fmt.Errorf("link an agent: %w", err)
		}
	}
	return w.id, nil
}

// copyContent sets on the row the content the component was stored with; without one the
// revision is not complete.
func copyContent(p *sqlgen.InsertComponentRevisionParams, c *deployment.RevisionContent) error {
	if c == nil {
		return nil
	}
	p.ContentComplete, p.UseSudo, p.ImageCommand, p.ImageServicePorts = true, c.UseSudo, c.ImageCommand, c.ServicePorts
	p.SupplementaryGids = append(p.SupplementaryGids, c.SupplementaryGIDs...)
	p.ContainerUid, p.ContainerMainGid = int4(c.UID), int4(c.MainGID)
	if c.Interpolation != nil {
		raw, err := json.Marshal(c.Interpolation.Delimiters)
		if err != nil {
			return fmt.Errorf("write the delimiters: %w", err)
		}
		p.InterpolationDelimiters = raw
	}
	return nil
}

func (w *componentDeployment) insertRevision(ctx context.Context, tx pgx.Tx) error {
	q, r := w.c.q, w.spec.Revision
	params := sqlgen.InsertComponentRevisionParams{
		DeploymentID: w.id, ImageID: r.ImageID, ResourceGroupID: &w.spec.Deployment.ResourceGroupID,
		ClusterMode: string(r.ClusterMode), ClusterSize: r.ClusterSize, ResourceOpts: r.ResourceOpts,
		Environ: r.Environ, StartupCommand: optional(r.StartupCommand), BootstrapScript: optional(r.BootstrapScript), CallbackUrl: optional(r.CallbackURL),
		TerminationGracePeriod: r.TerminationGracePeriod, DeviceModelID: r.DeviceModelID, CudaDevices: r.CudaDevices,
		SupplementaryGids: []int32{},
	}
	if err := copyContent(&params, r.Content); err != nil {
		return err
	}
	if h := r.HealthCheck; h != nil {
		params.HealthCheckPort, params.HealthCheckPath = int4(&h.Port), optional(&h.Path)
		params.HealthCheckInterval = pgtype.Float8{Float64: h.Interval, Valid: true}
		params.HealthCheckMaxRetries = int4(&h.MaxRetries)
		params.HealthCheckInitialDelay = pgtype.Float8{Float64: h.InitialDelay, Valid: true}
		params.HealthCheckMaxWaitTime = pgtype.Float8{Float64: h.MaxWaitTime, Valid: true}
		params.HealthCheckExpectedStatusCode = int4(&h.ExpectedStatusCode)
	}
	if e := r.MetricsEndpoint; e != nil {
		params.MetricsPort, params.MetricsPath = int4(&e.Port), optional(&e.Path)
	}
	id, err := q.InsertComponentRevision(ctx, tx, params)
	if err != nil {
		return fmt.Errorf("write the revision: %w", err)
	}
	w.revision = id
	for i, p := range r.Ports {
		err := q.InsertComponentRevisionPort(ctx, tx, sqlgen.InsertComponentRevisionPortParams{
			RevisionID: id, Position: int32(i), Port: p.Port, Protocol: string(p.Protocol)})
		if err != nil {
			return fmt.Errorf("write a port: %w", err)
		}
	}
	for _, s := range r.Slots {
		quantity, err := numeric(s.Quantity)
		if err != nil {
			return err
		}
		err = q.InsertComponentRevisionSlot(ctx, tx, sqlgen.InsertComponentRevisionSlotParams{RevisionID: id, ResourceSlotTypeID: s.TypeID, Quantity: quantity})
		if err != nil {
			return fmt.Errorf("write a resource slot: %w", err)
		}
	}
	for _, mount := range r.Mounts {
		err := q.InsertComponentRevisionMount(ctx, tx, sqlgen.InsertComponentRevisionMountParams{
			RevisionID: id, VfolderID: mount.VFolderID, MountDestination: optional(mount.Destination),
			MountPermission: mount.Permission, Subpath: optional(mount.Subpath)})
		if err != nil {
			return fmt.Errorf("write a mount: %w", err)
		}
	}
	return nil
}

func (w *componentDeployment) Record(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) error {
	state := history.StateChange{Target: id.Runtime(), To: lifecycle.State(deployment.StatePending)}
	if err := w.c.history.RecordState(ctx, tx, state); err != nil {
		return err
	}
	err := w.c.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: id.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredState(deployment.DesiredReady)})
	if err != nil {
		return err
	}
	// The backend refers to the graph node, which is there after Insert.
	return w.createFrontends(ctx, tx)
}

func (*componentDeployment) Target(id entity.DeploymentID) entity.RuntimeID { return id.Runtime() }

func (w *componentDeployment) CreatedIn(entity.DeploymentID) []entity.RuntimeID {
	return []entity.RuntimeID{w.spec.Deployment.ProjectID.Runtime(), w.spec.Deployment.OwnerID.Runtime()}
}

func (*componentDeployment) Preconditions() []row.Precondition { return nil }

// componentModel writes the model deployment of a component, with its first model revision. It
// has no node: the permission on the deployment decides it.
type componentModel struct{ w *componentDeployment }

func (m componentModel) Insert(ctx context.Context, tx pgx.Tx) (entity.DeploymentID, error) {
	q, r := m.w.c.q, *m.w.spec.ModelRevision
	id := m.w.id
	if err := q.InsertComponentModelDeployment(ctx, tx, id); err != nil {
		return id, fmt.Errorf("write the model deployment: %w", err)
	}
	mount := r.ModelMount
	revision, err := q.InsertComponentModelRevision(ctx, tx, sqlgen.InsertComponentModelRevisionParams{
		ModelDeploymentID: id, DeploymentRevisionID: uuid.NullUUID{UUID: m.w.revision, Valid: true}, ImageID: r.ImageID,
		ClusterMode: string(r.ClusterMode), ClusterSize: r.ClusterSize, ResourceOpts: r.ResourceOpts, Environ: r.Environ,
		ModelVfolderID: mount.VFolderID, ModelMountDestination: mount.Destination, ModelMountSubpath: optional(mount.Subpath),
		ModelMountPermission: mount.Permission, RuntimeVariantID: r.RuntimeVariantID,
		ModelDefinitionPath: optional(mount.DefinitionPath), ModelDefinitionOverride: r.ModelDefinitionOverride,
		RevisionPresetID: r.RevisionPresetID, DeviceModelID: r.DeviceModelID, CudaDevices: r.CudaDevices,
	})
	if err != nil {
		return id, fmt.Errorf("write the model revision: %w", err)
	}
	for _, s := range r.Slots {
		quantity, err := numeric(s.Quantity)
		if err != nil {
			return id, err
		}
		err = q.InsertComponentModelRevisionSlot(ctx, tx, sqlgen.InsertComponentModelRevisionSlotParams{RevisionID: revision, ResourceSlotTypeID: s.TypeID, Quantity: quantity})
		if err != nil {
			return id, fmt.Errorf("write a resource slot: %w", err)
		}
	}
	for _, v := range r.Mounts {
		err := q.InsertComponentModelRevisionMount(ctx, tx, sqlgen.InsertComponentModelRevisionMountParams{
			RevisionID: revision, VfolderID: v.VFolderID, MountDestination: optional(v.Destination),
			MountPermission: v.Permission, Subpath: optional(v.Subpath)})
		if err != nil {
			return id, fmt.Errorf("write a mount: %w", err)
		}
	}
	for _, v := range r.PresetValues {
		err := q.InsertComponentModelRevisionPresetValue(ctx, tx, sqlgen.InsertComponentModelRevisionPresetValueParams{
			RevisionID: revision, RuntimeVariantPresetID: v.RuntimeVariantPresetID, PresetTarget: v.PresetTarget,
			ValueType: v.ValueType, Key: v.Key, Value: v.Value})
		if err != nil {
			return id, fmt.Errorf("write a preset value: %w", err)
		}
	}
	return id, nil
}

func optional(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

func int4(p *int32) pgtype.Int4 {
	if p == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *p, Valid: true}
}

// numeric is the quantity of a slot as the database takes it.
func numeric(quantity string) (pgtype.Numeric, error) {
	var out pgtype.Numeric
	if err := out.Scan(quantity); err != nil {
		return out, fmt.Errorf("read the quantity %q of a resource slot: %w", quantity, err)
	}
	return out, nil
}
