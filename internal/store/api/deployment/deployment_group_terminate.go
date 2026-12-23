package deploymentstore

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// The termination of a group and the removal of a component need a permission on the
// components, which References names with no transaction: the components are read first, and
// the write, under the lock of the group, is a conflict when they changed.

// componentRef is what the permission of a component is decided from.
type componentRef struct {
	id         uuid.UUID
	name       string
	kind       deployment.DeploymentGroupComponentKind
	deployment entity.DeploymentID
	deployed   bool
}

// seenGroup is the components of a group as read before the write. err is the failure of that
// read, which the write answers when its gate passes.
type seenGroup struct {
	project    entity.ProjectID
	components []componentRef
	err        error
}

func (g seenGroup) named(name string) (componentRef, bool) {
	i := slices.IndexFunc(g.components, func(c componentRef) bool { return c.name == name })
	if i < 0 {
		return componentRef{}, false
	}
	return g.components[i], true
}

// kindReference is the SOFT_DELETE of the kind of the component in the project, asked of a
// component with no deployment.
func (c componentRef) kindReference(project entity.ProjectID) rbac.Requirement {
	return rbac.ScopeRequirement{Op: deployment.ComponentRemoveOperation(c.kind), Scopes: []entity.RuntimeID{project.Runtime()}}
}

// reference is the SOFT_DELETE of the deployment of the component.
func (c componentRef) reference() rbac.Requirement {
	id := c.deployment.Runtime()
	if c.kind == deployment.ComponentModelDeployment {
		id = entity.NewID[modeldeployment.Kind](c.deployment.UUID()).Runtime()
	}
	return rbac.SingleRequirement{Op: deployment.ComponentTerminateOperation(c.kind), ID: id}
}

func (s *Store) componentRefs(ctx context.Context, tx pgx.Tx, id deploymentgroup.DeploymentGroupID) ([]componentRef, error) {
	rows, err := s.q.ListDeploymentGroupComponents(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, deploymentgroup.Kind{}.Type(), errcode.Read)
	}
	out := make([]componentRef, len(rows))
	for i, r := range rows {
		out[i] = refOf(r)
	}
	return out, nil
}

func refOf(r sqlgen.ListDeploymentGroupComponentsRow) componentRef {
	return componentRef{id: r.ID, name: r.Name, kind: deployment.DeploymentGroupComponentKind(r.Kind), deployment: r.DeploymentID, deployed: r.Deployed}
}

type componentsRead struct {
	s  *Store
	id deploymentgroup.DeploymentGroupID
	op rbac.SingleOp
}

func (r componentsRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: r.op, ID: r.id.Runtime()}
}

func (componentsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r componentsRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (seenGroup, error) {
	group, err := deploymentGroupRows{s: r.s}.Read(ctx, tx, r.id, errcode.Read)
	if err != nil {
		return seenGroup{}, err
	}
	components, err := r.s.componentRefs(ctx, tx, r.id)
	return seenGroup{project: group.ProjectID, components: components}, err
}

func (s *Store) seeComponents(ctx context.Context, id deploymentgroup.DeploymentGroupID, op rbac.SingleOp) seenGroup {
	seen, err := pipeline.Read(ctx, s.std.Pipeline, componentsRead{s: s, id: id, op: op})
	if err != nil {
		return seenGroup{err: err}
	}
	return seen
}

// changedGroup is a group after a request and whether the request changed it.
type changedGroup struct {
	group   deployment.DeploymentGroup
	changed bool
}

// TerminateDeploymentGroup requests the termination of a group: desired_state becomes
// terminated, and the worker ends the components in order. The gate is the SOFT_DELETE of the
// group and of each component: of its deployment, or of its kind in the project while it has
// none. A repeated request writes nothing.
func (s *Store) TerminateDeploymentGroup(ctx context.Context, id deploymentgroup.DeploymentGroupID) (deployment.DeploymentGroup, error) {
	t, err := s.terminateDeploymentGroup(ctx, id, deployment.TerminateDeploymentGroupOperation())
	if err != nil {
		return deployment.DeploymentGroup{}, err
	}
	if t.changed {
		s.std.Wakeup.Notify(deploymentgroup.Kind{}.Type())
	}
	return t.group, nil
}

// PartialBulkTerminateDeploymentGroup requests the termination of each group of ids, each in a
// transaction of its own: a bulk write takes no references.
func (s *Store) PartialBulkTerminateDeploymentGroup(ctx context.Context, ids []deploymentgroup.DeploymentGroupID) (query.Partial[deploymentgroup.DeploymentGroupID, deployment.DeploymentGroup], error) {
	var out query.Partial[deploymentgroup.DeploymentGroupID, deployment.DeploymentGroup]
	op := deployment.PartialBulkTerminateDeploymentGroupOperation()
	if err := deployment.ValidateDeploymentGroupIDs(op.CodeOperation, ids); err != nil {
		return out, err
	}
	changed := false
	for _, id := range ids {
		t, err := s.terminateDeploymentGroup(ctx, id, op)
		if err != nil {
			out.Failed = append(out.Failed, query.Failure[deploymentgroup.DeploymentGroupID]{ID: id, Err: err})
			continue
		}
		out.Successes = append(out.Successes, t.group)
		changed = changed || t.changed
	}
	if changed {
		s.std.Wakeup.Notify(deploymentgroup.Kind{}.Type())
	}
	return out, nil
}

func (s *Store) terminateDeploymentGroup(ctx context.Context, id deploymentgroup.DeploymentGroupID, op rbac.SingleOp) (changedGroup, error) {
	seen := s.seeComponents(ctx, id, op)
	return pipeline.Write(ctx, s.std.Pipeline, terminateGroupWrite{s: s, id: id, op: op, seen: seen})
}

type terminateGroupWrite struct {
	s    *Store
	id   deploymentgroup.DeploymentGroupID
	op   rbac.SingleOp
	seen seenGroup
}

func (w terminateGroupWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: w.op, ID: w.id.Runtime()}
}

func (w terminateGroupWrite) References() []rbac.Requirement {
	var refs []rbac.Requirement
	var kinds []deployment.DeploymentGroupComponentKind
	for _, c := range w.seen.components {
		switch {
		case c.deployed:
			refs = append(refs, c.reference())
		case !slices.Contains(kinds, c.kind):
			kinds = append(kinds, c.kind)
			refs = append(refs, c.kindReference(w.seen.project))
		}
	}
	return refs
}

func (w terminateGroupWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (changedGroup, error) {
	var none changedGroup
	s, id, typ, op := w.s, w.id, deploymentgroup.Kind{}.Type(), w.op.CodeOperation
	group, err := s.lockDeploymentGroup(ctx, tx, id, op)
	if err != nil {
		return none, err
	}
	changed := deployment.DesiredState(group.DesiredState) != deployment.DesiredTerminated
	if changed {
		if w.seen.err != nil {
			return none, w.seen.err
		}
		now, err := s.componentRefs(ctx, tx, id)
		if err != nil {
			return none, err
		}
		if !slices.Equal(now, w.seen.components) {
			return none, deployment.DeploymentGroupConflict(op, "the components of the group changed while the request was read; send it again")
		}
		if _, err := s.q.TerminateDeploymentGroup(ctx, tx, id); err != nil {
			return none, db.TranslateError(err, typ, op)
		}
		err = s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
			Target: id.Runtime(),
			From:   lifecycle.DesiredState(deployment.DesiredReady),
			To:     lifecycle.DesiredState(deployment.DesiredTerminated),
		})
		if err != nil {
			return none, err
		}
	}
	got, err := deploymentGroupRows{s: s}.Read(ctx, tx, id, op)
	if err != nil {
		return none, err
	}
	return changedGroup{group: got, changed: changed}, nil
}

// RemoveDeploymentGroupComponent removes a component, with the UPDATE of the group and the
// SOFT_DELETE of the component: of its deployment, or of its kind in the project while it has
// none. A component with no deployment is deleted at once, with the access tokens issued to it;
// one with a deployment becomes terminating for the worker to end. A component another depends
// on is a conflict.
func (s *Store) RemoveDeploymentGroupComponent(ctx context.Context, in deployment.RemoveDeploymentGroupComponentInput) (deployment.DeploymentGroup, error) {
	seen := s.seeComponents(ctx, in.GroupID, deployment.RemoveDeploymentGroupComponentOperation())
	t, err := pipeline.Write(ctx, s.std.Pipeline, removeComponentWrite{s: s, in: in, seen: seen})
	if err != nil {
		return deployment.DeploymentGroup{}, err
	}
	if t.changed {
		s.std.Wakeup.Notify(deploymentgroup.Kind{}.Type())
	}
	return t.group, nil
}

type removeComponentWrite struct {
	s    *Store
	in   deployment.RemoveDeploymentGroupComponentInput
	seen seenGroup
}

func (w removeComponentWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.RemoveDeploymentGroupComponentOperation(), ID: w.in.GroupID.Runtime()}
}

func (w removeComponentWrite) References() []rbac.Requirement {
	c, ok := w.seen.named(w.in.Name)
	switch {
	case !ok:
		return nil
	case c.deployed:
		return []rbac.Requirement{c.reference()}
	}
	return []rbac.Requirement{c.kindReference(w.seen.project)}
}

func (w removeComponentWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (changedGroup, error) {
	var none changedGroup
	s, id, typ, op := w.s, w.in.GroupID, deploymentgroup.Kind{}.Type(), errcode.Update
	group, err := s.lockDeploymentGroup(ctx, tx, id, op)
	if err != nil {
		return none, err
	}
	if err := deployment.CheckComponentRemovable(deployment.DeploymentGroupState(group.State), deployment.DesiredState(group.DesiredState)); err != nil {
		return none, err
	}
	if w.seen.err != nil {
		return none, w.seen.err
	}
	rows, err := s.q.ListDeploymentGroupComponents(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return none, db.TranslateError(err, typ, op)
	}
	i := slices.IndexFunc(rows, func(r sqlgen.ListDeploymentGroupComponentsRow) bool { return r.Name == w.in.Name })
	if i < 0 {
		return none, deployment.DeploymentGroupNotFound(op)
	}
	c := refOf(rows[i])
	if seen, ok := w.seen.named(w.in.Name); !ok || seen != c {
		return none, deployment.DeploymentGroupConflict(op, "the components of the group changed while the request was read; send it again")
	}
	switch deployment.DeploymentGroupComponentState(rows[i].State) {
	case deployment.ComponentTerminating, deployment.ComponentTerminated:
		got, err := deploymentGroupRows{s: s}.Read(ctx, tx, id, op)
		return changedGroup{group: got}, err
	case deployment.ComponentWaiting, deployment.ComponentCreated, deployment.ComponentFailed:
	}
	// The foreign key of a dependency is checked at the commit, so the dependents are read.
	depended, err := s.q.DeploymentGroupComponentHasDependents(ctx, tx, c.id)
	switch {
	case err != nil:
		return none, db.TranslateError(err, typ, op)
	case depended:
		return none, deployment.DeploymentGroupConflict(op, "another component depends on the component")
	}
	if c.deployed {
		err = s.q.TerminateDeploymentGroupComponent(ctx, tx, c.id)
	} else if err = s.q.DeleteDeploymentGroupComponentTokens(ctx, tx, c.id); err == nil {
		err = s.q.DeleteDeploymentGroupComponent(ctx, tx, c.id)
	}
	if err != nil {
		return none, db.TranslateError(err, typ, op)
	}
	got, err := s.touchedDeploymentGroup(ctx, tx, id)
	if err != nil {
		return none, err
	}
	return changedGroup{group: got, changed: true}, nil
}
