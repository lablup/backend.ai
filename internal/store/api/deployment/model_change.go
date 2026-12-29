package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// deploymentOf is the id of the deployment a model deployment owns.
func deploymentOf(id modeldeployment.ModelDeploymentID) entity.DeploymentID {
	return entity.NewID[entity.DeploymentKind](id.UUID())
}

// deploymentsOf is deploymentOf of each id.
func deploymentsOf(ids []modeldeployment.ModelDeploymentID) []entity.DeploymentID {
	out := make([]entity.DeploymentID, len(ids))
	for i, id := range ids {
		out[i] = deploymentOf(id)
	}
	return out
}

// modelIDOf is the id of the model deployment that owns a deployment.
func modelIDOf(id entity.DeploymentID) modeldeployment.ModelDeploymentID {
	return entity.NewID[modeldeployment.Kind](id.UUID())
}

func modelIDs(ids []entity.DeploymentID) []modeldeployment.ModelDeploymentID {
	out := make([]modeldeployment.ModelDeploymentID, len(ids))
	for i, id := range ids {
		out[i] = modelIDOf(id)
	}
	return out
}

// modelPartial names the failed items of a bulk request on the deployments of model deployments
// by the model deployments.
func modelPartial(in query.Partial[entity.DeploymentID, deployment.ModelDeployment]) query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment] {
	out := query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment]{Successes: in.Successes}
	for _, f := range in.Failed {
		out.Failed = append(out.Failed, query.Failure[modeldeployment.ModelDeploymentID]{ID: modelIDOf(f.ID), Err: f.Err})
	}
	return out
}

// modelUpdateItem is a deployment.ModelUpdateItem named by the id of its deployment.
type modelUpdateItem struct{ item deployment.ModelUpdateItem }

func (it modelUpdateItem) ItemID() entity.DeploymentID { return deploymentOf(it.item.ID) }

func (it modelUpdateItem) ItemInput() deployment.ModelUpdateInput { return it.item.ItemInput() }

// checkModel answers NotFound for an id with no model deployment, which a superadmin passes
// the gate with.
func (s *Store) checkModel(ctx context.Context, tx pgx.Tx, id modeldeployment.ModelDeploymentID, op errcode.Operation) error {
	_, err := modelRows{s: s}.Read(ctx, tx, deploymentOf(id), op)
	return err
}

// AddModelRevision adds a model revision and the deployment revision made from it, as
// AddRevision adds one. The gate is the UPDATE of the model deployment with the READ of the
// image and the folders. file is what the read of ModelRevisionFileRequest gave.
func (s *Store) AddModelRevision(ctx context.Context, in deployment.AddModelRevisionInput, file deployment.ModelFile) (deployment.ModelRevision, error) {
	if err := in.Validate(); err != nil {
		return deployment.ModelRevision{}, err
	}
	images, err := s.presetImages(ctx, errcode.Update, in.Revision)
	if err != nil {
		return deployment.ModelRevision{}, err
	}
	v, err := pipeline.Write(ctx, s.std.Pipeline, addModelRevisionWrite{s: s, in: in, images: images, file: file})
	if err != nil {
		return deployment.ModelRevision{}, err
	}
	if in.Revision.Activate {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return v, nil
}

type addModelRevisionWrite struct {
	s      *Store
	in     deployment.AddModelRevisionInput
	images presetImages
	file   deployment.ModelFile
}

func (w addModelRevisionWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.AddModelRevisionOperation(), ID: deploymentOf(w.in.ModelDeploymentID).Runtime()}
}

func (w addModelRevisionWrite) References() []rbac.Requirement {
	return append(revisionReferences(errcode.Update, w.in.Revision, w.images), recipeReferences(errcode.Update, w.in.Started)...)
}

func (w addModelRevisionWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.ModelRevision, error) {
	var none deployment.ModelRevision
	s, op := w.s, errcode.Update
	if err := s.checkModel(ctx, tx, w.in.ModelDeploymentID, op); err != nil {
		return none, err
	}
	cur, err := s.lockForRevision(ctx, tx, deploymentOf(w.in.ModelDeploymentID))
	if err != nil {
		return none, err
	}
	if err := s.lockStartRecipe(ctx, tx, op, w.in.Started); err != nil {
		return none, err
	}
	added, err := s.writeRevision(ctx, tx, revisionWrite{cur: cur, in: w.in.Revision, images: w.images, model: true, file: w.file, started: w.in.Started})
	if err != nil {
		return none, err
	}
	id := entity.NewFieldID[deployment.ModelRevisionKind](added.modelRevision)
	got, err := s.loadModelRevisions(ctx, tx, []deployment.ModelRevisionID{id})
	if err != nil {
		return none, err
	}
	return got[id], nil
}

// ActivateModelRevision makes the deployment revision of a model revision the target revision,
// as ActivateRevision does, with the UPDATE of the model deployment. A model revision of
// another model deployment is not found, and one whose deployment revision was removed is a
// conflict.
func (s *Store) ActivateModelRevision(ctx context.Context, in deployment.ActivateModelInput) (deployment.ModelDeployment, error) {
	res, err := pipeline.Write(ctx, s.std.Pipeline, activateModelWrite{s: s, in: in})
	if err != nil {
		return deployment.ModelDeployment{}, err
	}
	if res.changed {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return res.model, nil
}

type activatedModel struct {
	model   deployment.ModelDeployment
	changed bool
}

type activateModelWrite struct {
	s  *Store
	in deployment.ActivateModelInput
}

func (w activateModelWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.ActivateModelRevisionOperation(), ID: deploymentOf(w.in.ModelDeploymentID).Runtime()}
}

func (w activateModelWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (activatedModel, error) {
	var none activatedModel
	s, op, id := w.s, errcode.Update, w.in.ModelDeploymentID
	if err := s.checkModel(ctx, tx, id, op); err != nil {
		return none, err
	}
	// The lock keeps the revision history limit from removing the revision read next.
	if _, err := s.lockForRevision(ctx, tx, deploymentOf(id)); err != nil {
		return none, err
	}
	target, found, err := db.Optional(s.q.GetModelRevisionTarget(ctx, tx, sqlgen.GetModelRevisionTargetParams{ID: w.in.RevisionID.UUID(), ModelDeploymentID: id}))
	switch {
	case err != nil:
		return none, db.TranslateError(err, modeldeployment.Kind{}.Type(), op)
	case !found:
		return none, deployment.ModelNotFound(op)
	case !target.Valid:
		return none, deployment.Conflict(op, "the revision history limit removed the deployment revision of the model revision")
	}
	a, err := s.activate(ctx, tx, deployment.ActivateInput{DeploymentID: deploymentOf(id), RevisionID: entity.NewFieldID[deployment.RevisionKind](target.UUID)})
	if err != nil {
		return none, err
	}
	m, err := modelRows{s: s}.Read(ctx, tx, deploymentOf(id), op)
	if err != nil {
		return none, err
	}
	return activatedModel{model: m, changed: a.changed}, nil
}

// Updatable refuses a model deployment whose deployment has a requested termination.
func (modelRows) Updatable(cur deployment.ModelDeployment) error {
	return deployment.CheckUpdatable(cur.DesiredState)
}

func (r modelRows) UpdateRow(id entity.DeploymentID, in deployment.ModelUpdateInput) row.Updater[deployment.ModelDeployment] {
	return modelUpdateSpec{rows: r, id: modelIDOf(id), deployment: updateSpec{q: r.s.q, store: r.s, id: id, in: in.Deployment(), woke: r.woke, model: true}}
}

// modelUpdateSpec updates the deployment of a model deployment and reads the model deployment.
type modelUpdateSpec struct {
	rows       modelRows
	id         modeldeployment.ModelDeploymentID
	deployment updateSpec
}

func (u modelUpdateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[deployment.ModelDeployment], error) {
	var none row.Updated[deployment.ModelDeployment]
	if err := u.rows.s.checkModel(ctx, tx, u.id, errcode.Update); err != nil {
		return none, err
	}
	d, err := u.deployment.Update(ctx, tx)
	if err != nil || d.Change == row.Missing {
		return none, err
	}
	m, err := u.rows.Read(ctx, tx, deploymentOf(u.id), errcode.Update)
	if err != nil {
		return none, err
	}
	return row.Updated[deployment.ModelDeployment]{Value: m, Change: d.Change}, nil
}

func (u modelUpdateSpec) Guards() []row.Guard { return u.deployment.Guards() }

// UpdateModel changes a model deployment as Update changes its deployment, with the UPDATE of
// the model deployment.
func (s *Store) UpdateModel(ctx context.Context, id modeldeployment.ModelDeploymentID, in deployment.ModelUpdateInput) (deployment.ModelDeployment, error) {
	var woke bool
	m, err := standard.Update(ctx, s.std, modelRows{s: s, woke: &woke}, modelUpdateItem{item: deployment.ModelUpdateItem{ID: id, Input: in}})
	if err != nil {
		return m, err
	}
	if woke {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return m, nil
}

// PartialBulkUpdateModel updates each model deployment of items.
func (s *Store) PartialBulkUpdateModel(ctx context.Context, items []deployment.ModelUpdateItem) (query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment], error) {
	var woke bool
	list := make([]modelUpdateItem, len(items))
	for i, it := range items {
		list[i] = modelUpdateItem{item: it}
	}
	partial, err := standard.PartialBulkUpdate(ctx, s.std, modelRows{s: s, woke: &woke}, list)
	res := modelPartial(partial)
	if err != nil {
		return res, err
	}
	if woke {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return res, nil
}

// terminatedModel is a model deployment after a termination request and whether the request
// changed its deployment.
type terminatedModel struct {
	model   deployment.ModelDeployment
	changed bool
}

func (s *Store) terminateModel(ctx context.Context, tx pgx.Tx, id modeldeployment.ModelDeploymentID, force bool) (terminatedModel, error) {
	var none terminatedModel
	op := deployment.TerminateModelOperation(force).CodeOperation
	if err := s.checkModel(ctx, tx, id, op); err != nil {
		return none, err
	}
	t, err := s.terminate(ctx, tx, deploymentOf(id), force)
	if err != nil {
		return none, err
	}
	m, err := modelRows{s: s}.Read(ctx, tx, deploymentOf(id), op)
	if err != nil {
		return none, err
	}
	return terminatedModel{model: m, changed: t.changed}, nil
}

// TerminateModel requests the termination of the deployment of a model deployment, as
// Terminate does, with the SOFT_DELETE of the model deployment (HARD_DELETE for a forced one).
func (s *Store) TerminateModel(ctx context.Context, id modeldeployment.ModelDeploymentID, in deployment.TerminateInput) (deployment.ModelDeployment, error) {
	t, err := pipeline.Write(ctx, s.std.Pipeline, terminateModelWrite{s: s, id: id, force: in.Force})
	if err != nil {
		return deployment.ModelDeployment{}, err
	}
	if t.changed {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return t.model, nil
}

type terminateModelWrite struct {
	s     *Store
	id    modeldeployment.ModelDeploymentID
	force bool
}

func (w terminateModelWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.TerminateModelOperation(w.force), ID: deploymentOf(w.id).Runtime()}
}

func (w terminateModelWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (terminatedModel, error) {
	return w.s.terminateModel(ctx, tx, w.id, w.force)
}

// PartialBulkTerminateModel requests the termination of each model deployment of ids.
func (s *Store) PartialBulkTerminateModel(ctx context.Context, in deployment.BulkTerminateModelInput) (query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment], error) {
	var none query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment]
	if err := deployment.ValidateModelBulkIDs(deployment.PartialBulkTerminateModelOperation(in.Force).CodeOperation, in.IDs); err != nil {
		return none, err
	}
	res, err := pipeline.WriteBulk(ctx, s.std.Pipeline, bulkTerminateModelWrite{s: s, ids: in.IDs, force: in.Force})
	if err != nil {
		return none, err
	}
	out := query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment]{Failed: res.Failed}
	changed := false
	for _, t := range res.Successes {
		out.Successes = append(out.Successes, t.model)
		changed = changed || t.changed
	}
	if changed {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return out, nil
}

type bulkTerminateModelWrite struct {
	s     *Store
	ids   []modeldeployment.ModelDeploymentID
	force bool
}

func (w bulkTerminateModelWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: deployment.PartialBulkTerminateModelOperation(w.force), Kind: rbac.BulkEntities}
}

func (w bulkTerminateModelWrite) Items() []modeldeployment.ModelDeploymentID { return w.ids }

func (bulkTerminateModelWrite) Targets(id modeldeployment.ModelDeploymentID) []entity.RuntimeID {
	return []entity.RuntimeID{deploymentOf(id).Runtime()}
}

func (w bulkTerminateModelWrite) Write(ctx context.Context, tx pgx.Tx, id modeldeployment.ModelDeploymentID) (terminatedModel, error) {
	return w.s.terminateModel(ctx, tx, id, w.force)
}

// PurgeModel deletes a model deployment and the deployment it owns at once, with the
// HARD_DELETE of the model deployment. A deployment that is not terminated is a conflict.
func (s *Store) PurgeModel(ctx context.Context, id modeldeployment.ModelDeploymentID) (deployment.ModelDeployment, error) {
	return standard.PurgeNow(ctx, s.std, modelRows{s: s}, deploymentOf(id))
}

// Lock holds the deployment row of the model deployment and reads it.
func (r modelRows) Lock(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, op errcode.Operation) (deployment.ModelDeployment, error) {
	_, found, err := db.Optional(r.s.q.LockModelDeployment(ctx, tx, modelIDOf(id)))
	switch {
	case err != nil:
		return deployment.ModelDeployment{}, db.TranslateError(err, r.Type(), op)
	case !found:
		return deployment.ModelDeployment{}, deployment.ModelNotFound(op)
	}
	return r.Read(ctx, tx, id, op)
}

func (r modelRows) PurgeRow(id entity.DeploymentID) row.Purger {
	return modelPurger{s: r.s, id: modelIDOf(id)}
}

// modelPurger deletes the deployment of a model deployment (Store.deleteDeployment).
// row.Purge tears down the node of the deployment.
type modelPurger struct {
	s  *Store
	id modeldeployment.ModelDeploymentID
}

func (p modelPurger) Conflicts() []row.Conflict {
	dep := deploymentOf(p.id)
	return []row.Conflict{
		notTerminated{s: p.s, id: dep, check: deployment.CheckPurgeableModel},
		inDeploymentGroup{s: p.s, id: dep, op: errcode.Purge},
	}
}

func (p modelPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	return p.s.deleteDeployment(ctx, tx, deploymentOf(p.id), modeldeployment.Kind{}.Type())
}

func (p modelPurger) Target() entity.RuntimeID { return deploymentOf(p.id).Runtime() }

func (modelPurger) Guards() []row.Guard { return nil }
