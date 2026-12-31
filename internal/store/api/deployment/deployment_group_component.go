package deploymentstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// AddDeploymentGroupComponent adds a waiting component to a ready group. The gate is the UPDATE
// of the group with the CREATE of the component kind in its project and the references of the
// creation of the component. file is what was read for DeploymentGroupComponentFileRequest.
func (s *Store) AddDeploymentGroupComponent(ctx context.Context, in deployment.AddDeploymentGroupComponentInput, file deployment.ModelFile) (deployment.DeploymentGroup, error) {
	var none deployment.DeploymentGroup
	if err := in.Validate(); err != nil {
		return none, err
	}
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errcode.NewEntity(deploymentgroup.Kind{}.Type(), errcode.Update, errcode.Unauthorized).WithMsg("no acting user")
	}
	images, err := s.presetImages(ctx, errcode.Update, in.Component.Create.Revision)
	if err != nil {
		return none, err
	}
	g, err := pipeline.Write(ctx, s.std.Pipeline, addComponentWrite{s: s, in: in, images: images, user: actor.ID, file: file})
	if err != nil {
		return none, err
	}
	s.std.Wakeup.Notify(deploymentgroup.Kind{}.Type())
	return g, nil
}

type addComponentWrite struct {
	s      *Store
	in     deployment.AddDeploymentGroupComponentInput
	images presetImages
	user   entity.UserID
	file   deployment.ModelFile
}

func (w addComponentWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.AddDeploymentGroupComponentOperation(), ID: w.in.GroupID.Runtime()}
}

// References name the project of the request, which the body checks to be the one of the group.
func (w addComponentWrite) References() []rbac.Requirement {
	c := w.in.Component
	return componentReferences(c.Create.ProjectID, []deployment.DeploymentGroupComponentInput{c}, w.images)
}

func (w addComponentWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.DeploymentGroup, error) {
	var none deployment.DeploymentGroup
	s, id, in, typ, op := w.s, w.in.GroupID, w.in.Component, deploymentgroup.Kind{}.Type(), errcode.Update
	group, err := s.lockDeploymentGroup(ctx, tx, id, op)
	if err != nil {
		return none, err
	}
	if group.ProjectID != in.Create.ProjectID {
		return none, deployment.InvalidDeploymentGroup(op, "the project of the component is not the one of the group")
	}
	if err := deployment.CheckComponentAddable(deployment.DeploymentGroupState(group.State), deployment.DesiredState(group.DesiredState)); err != nil {
		return none, err
	}
	existing, err := s.q.ListDeploymentGroupComponents(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return none, db.TranslateError(err, typ, op)
	}
	if len(existing) >= deployment.MaxDeploymentGroupComponents {
		return none, deployment.InvalidDeploymentGroup(op, fmt.Sprintf("a group has at most %d components", deployment.MaxDeploymentGroupComponents))
	}
	byName := map[string]sqlgen.ListDeploymentGroupComponentsRow{}
	for _, c := range existing {
		byName[c.Name] = c
	}
	if _, ok := byName[in.Name]; ok {
		return none, deployment.InvalidDeploymentGroup(op, fmt.Sprintf("the component name %q is used more than once", in.Name))
	}
	var targets []sqlgen.ListDeploymentGroupComponentsRow
	for _, on := range in.DependsOn {
		target, ok := byName[on]
		switch state := deployment.DeploymentGroupComponentState(target.State); {
		case !ok:
			return none, deployment.InvalidDeploymentGroup(op, fmt.Sprintf("%q depends on %q, which is not a component", in.Name, on))
		case state == deployment.ComponentTerminating, state == deployment.ComponentTerminated:
			return none, deployment.DeploymentGroupConflict(op, fmt.Sprintf("the component %q is being removed", on))
		}
		targets = append(targets, target)
	}
	if err := s.checkDependencyPorts(ctx, tx, dependencyCheck{group: id, targets: targets}); err != nil {
		return none, err
	}
	settled, err := s.settleComponent(ctx, tx, componentRequest{
		in: in, user: w.user, images: w.images, file: w.file, path: deployment.AddedComponentPath})
	if err != nil {
		return none, err
	}
	added, err := s.insertComponent(ctx, tx, id, settled)
	if err != nil {
		return none, err
	}
	for _, on := range in.DependsOn {
		err := s.q.InsertDeploymentGroupDependency(ctx, tx, sqlgen.InsertDeploymentGroupDependencyParams{ComponentID: added, DependsOnComponentID: byName[on].ID})
		if err != nil {
			return none, db.TranslateError(err, typ, op)
		}
	}
	return s.touchedDeploymentGroup(ctx, tx, id)
}

// dependencyCheck is the components of a group an added component depends on.
type dependencyCheck struct {
	group   deploymentgroup.DeploymentGroupID
	targets []sqlgen.ListDeploymentGroupComponentsRow
}

// checkDependencyPorts refuses a dependency on a component with no port: of the active revisions
// of its deployment, or of its stored values while it has none.
func (s *Store) checkDependencyPorts(ctx context.Context, tx pgx.Tx, d dependencyCheck) error {
	typ, op := deploymentgroup.Kind{}.Type(), errcode.Update
	if len(d.targets) == 0 {
		return nil
	}
	rows, err := s.q.ListDeploymentGroupSpecs(ctx, tx, d.group)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	specs := map[string][]byte{}
	for _, r := range rows {
		specs[r.Name] = r.Spec
	}
	serving, err := s.dependencyRevisions(ctx, tx, d.targets)
	if err != nil {
		return err
	}
	for _, target := range d.targets {
		if target.Deployed {
			if err := deployment.CheckDependencyRevisions(op, target.Name, serving[target.DeploymentID]); err != nil {
				return err
			}
			continue
		}
		var spec deployment.DeploymentGroupSpec
		if err := json.Unmarshal(specs[target.Name], &spec); err != nil {
			return errcode.NewEntity(typ, op, errcode.Internal).WithMsg("a stored component cannot be read")
		}
		if err := deployment.CheckDependencyPorts(op, target.Name, spec.Revision.Ports); err != nil {
			return err
		}
	}
	return nil
}

// dependencyRevisions reads the ports of the active revisions of the deployments of the
// targets that have one, in one statement for the revisions and one for each of their parts.
func (s *Store) dependencyRevisions(ctx context.Context, tx pgx.Tx, targets []sqlgen.ListDeploymentGroupComponentsRow) (map[entity.DeploymentID][]deployment.RevisionPorts, error) {
	op := errcode.Update
	var deployed []uuid.UUID
	for _, t := range targets {
		if t.Deployed {
			deployed = append(deployed, t.DeploymentID.UUID())
		}
	}
	if len(deployed) == 0 {
		return nil, nil
	}
	active, err := s.q.ListDeploymentActiveRevisions(ctx, tx, deployed)
	if err != nil {
		return nil, db.TranslateError(err, deploymentgroup.Kind{}.Type(), op)
	}
	var ids []uuid.NullUUID
	for _, a := range active {
		ids = append(ids, a.CurrentRevisionID, a.TargetRevisionID)
	}
	ports, err := s.revisionPortsByID(ctx, tx, op, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[entity.DeploymentID][]deployment.RevisionPorts, len(active))
	for _, a := range active {
		for _, id := range []uuid.NullUUID{a.CurrentRevisionID, a.TargetRevisionID} {
			if p, ok := ports[id.UUID]; ok && id.Valid {
				out[a.ID] = append(out[a.ID], p)
			}
		}
	}
	return out, nil
}

func (s *Store) touchedDeploymentGroup(ctx context.Context, tx pgx.Tx, id deploymentgroup.DeploymentGroupID) (deployment.DeploymentGroup, error) {
	if err := s.q.TouchDeploymentGroup(ctx, tx, id); err != nil {
		return deployment.DeploymentGroup{}, db.TranslateError(err, deploymentgroup.Kind{}.Type(), errcode.Update)
	}
	return deploymentGroupRows{s: s}.Read(ctx, tx, id, errcode.Update)
}

// DeploymentGroupComponentFileRequest is DeploymentGroupFileRequests for
// AddDeploymentGroupComponent.
func (s *Store) DeploymentGroupComponentFileRequest(ctx context.Context, in deployment.AddDeploymentGroupComponentInput) (deployment.ModelFileRequest, error) {
	images, err := s.presetImages(ctx, errcode.Update, in.Component.Create.Revision)
	if err != nil {
		return deployment.ModelFileRequest{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, componentFileRead{add: addComponentWrite{s: s, in: in, images: images}})
}

type componentFileRead struct{ add addComponentWrite }

func (r componentFileRead) Requirement() rbac.Requirement { return r.add.Requirement() }

func (r componentFileRead) References() []rbac.Requirement { return r.add.References() }

func (componentFileRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r componentFileRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.ModelFileRequest, error) {
	c := r.add.in.Component
	if c.Kind != deployment.ComponentModelDeployment {
		return deployment.ModelFileRequest{}, nil
	}
	return r.add.s.modelFileOf(ctx, tx, errcode.Update, c.Create.Revision)
}
