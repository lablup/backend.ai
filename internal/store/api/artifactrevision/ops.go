package artifactrevisionstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/artifactrevision/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// request is one change of a revision: the action and, for an import, its input.
type request struct {
	action artifactrevision.Action
	id     entity.ArtifactRevisionID
	in     artifactrevision.ImportInput
}

// applied is the answer of a request: the revision and whether the request changed it.
type applied struct {
	value   artifactrevision.Revision
	changed bool
}

// Import requests the import of a revision: the new import_id, the target and desired_state
// available are written, and state returns to scanned. A revision that is available and no
// force is returned as it is. The gate is the UPDATE of the artifact; a target vfolder needs
// the UPDATE of the vfolder too, and a credential the READ of the credential and a type the
// entity extension of the registry takes. A revision that is pulling, verifying, cleaning, waiting for
// approval or has a request, and one whose artifact is soft deleted, is a conflict.
func (s *Store) Import(ctx context.Context, id entity.ArtifactRevisionID, in artifactrevision.ImportInput) (artifactrevision.Revision, error) {
	return s.single(ctx, artifactrevision.ImportOperation(), request{action: artifactrevision.ActionImport, id: id, in: in})
}

// Cancel withdraws the import request of a revision. A revision still in scanned loses the
// request at once; one that is pulling or verifying has its request set to scanned, and the
// worker stops the work and cleans up the files.
func (s *Store) Cancel(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error) {
	return s.single(ctx, artifactrevision.CancelOperation(), request{action: artifactrevision.ActionCancel, id: id})
}

// Cleanup requests the removal of the files of a revision that is waiting for approval,
// available, failed or rejected. The worker does it and the revision returns to scanned.
func (s *Store) Cleanup(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error) {
	return s.single(ctx, artifactrevision.CleanupOperation(), request{action: artifactrevision.ActionCleanup, id: id})
}

// Approve moves a revision that waits for approval to available.
func (s *Store) Approve(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error) {
	return s.single(ctx, artifactrevision.ApproveOperation(), request{action: artifactrevision.ActionApprove, id: id})
}

// Reject moves a revision that waits for approval to rejected.
func (s *Store) Reject(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error) {
	return s.single(ctx, artifactrevision.RejectOperation(), request{action: artifactrevision.ActionReject, id: id})
}

// PartialBulkImport imports each revision of items. An item that fails is in Failed and does
// not undo the others. A bulk write has no References, so an item with a target vfolder or a
// credential runs as an Import of its own, and the other items run as one bulk write. An error that is not an
// entity error is returned as the error of the call; the items done before it stay committed.
func (s *Store) PartialBulkImport(ctx context.Context, items []artifactrevision.ImportItem) (query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision], error) {
	ids := make([]entity.ArtifactRevisionID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := artifactrevision.ValidateBulkIDs(errcode.Update, ids); err != nil {
		return query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]{}, err
	}
	var plainIDs []entity.ArtifactRevisionID
	var withReferences []artifactrevision.ImportItem
	reqs := make(map[entity.ArtifactRevisionID]request, len(items))
	for _, it := range items {
		if it.Input.TargetVFolderID != nil || it.Input.CredentialID != nil {
			withReferences = append(withReferences, it)
			continue
		}
		plainIDs = append(plainIDs, it.ID)
		reqs[it.ID] = request{action: artifactrevision.ActionImport, id: it.ID, in: it.Input}
	}
	done := make(map[entity.ArtifactRevisionID]artifactrevision.Revision, len(items))
	failed := make(map[entity.ArtifactRevisionID]query.Failure[entity.ArtifactRevisionID], len(items))
	if len(plainIDs) > 0 {
		res, err := s.bulk(ctx, artifactrevision.PartialBulkImportOperation(), plainIDs, reqs)
		if err != nil {
			return query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]{}, err
		}
		for _, v := range res.Successes {
			done[v.ID] = v
		}
		for _, f := range res.Failed {
			failed[f.ID] = f
		}
	}
	for _, it := range withReferences {
		v, err := s.Import(ctx, it.ID, it.Input)
		if err != nil {
			if _, ok := err.(*errcode.Error); !ok {
				return query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]{}, err
			}
			failed[it.ID] = query.Failure[entity.ArtifactRevisionID]{ID: it.ID, Err: err}
			continue
		}
		done[it.ID] = v
	}
	var out query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]
	for _, it := range items {
		if v, ok := done[it.ID]; ok {
			out.Successes = append(out.Successes, v)
		} else if f, ok := failed[it.ID]; ok {
			out.Failed = append(out.Failed, f)
		}
	}
	return out, nil
}

// PartialBulkCleanup requests the cleanup of each revision of ids.
func (s *Store) PartialBulkCleanup(ctx context.Context, ids []entity.ArtifactRevisionID) (query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision], error) {
	reqs := make(map[entity.ArtifactRevisionID]request, len(ids))
	for _, id := range ids {
		reqs[id] = request{action: artifactrevision.ActionCleanup, id: id}
	}
	return s.bulk(ctx, artifactrevision.PartialBulkCleanupOperation(), ids, reqs)
}

func (s *Store) single(ctx context.Context, op rbac.SingleOp, req request) (artifactrevision.Revision, error) {
	out, err := pipeline.Write(ctx, s.std.Pipeline, singleWrite{s: s, op: op, req: req})
	if err != nil {
		return artifactrevision.Revision{}, err
	}
	if out.changed {
		s.std.Wakeup.Notify(artifactrevision.Type())
	}
	return out.value, nil
}

func (s *Store) bulk(ctx context.Context, op rbac.BulkOp, ids []entity.ArtifactRevisionID, reqs map[entity.ArtifactRevisionID]request) (query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision], error) {
	if err := artifactrevision.ValidateBulkIDs(op.CodeOperation, ids); err != nil {
		return query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]{}, err
	}
	res, err := pipeline.WriteBulk(ctx, s.std.Pipeline, &bulkWrite{s: s, op: op, ids: ids, reqs: reqs})
	if err != nil {
		return query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]{}, err
	}
	out := query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]{Failed: res.Failed}
	changed := false
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, r.value)
		changed = changed || r.changed
	}
	if changed {
		s.std.Wakeup.Notify(artifactrevision.Type())
	}
	return out, nil
}

// singleWrite is the write of one request. The gate asks the artifact that owns the revision.
type singleWrite struct {
	s   *Store
	op  rbac.SingleOp
	req request
}

func (w singleWrite) Requirement() rbac.Requirement { return rbac.FieldOwnerRequirement{Op: w.op} }

// References is the UPDATE of the vfolder and the READ of the credential an import names.
func (w singleWrite) References() []rbac.Requirement {
	if w.req.action != artifactrevision.ActionImport {
		return nil
	}
	var refs []rbac.Requirement
	if v := w.req.in.TargetVFolderID; v != nil {
		refs = append(refs, rbac.SingleRequirement{Op: artifactrevision.UpdateVFolderOperation(), ID: v.Runtime()})
	}
	if c := w.req.in.CredentialID; c != nil {
		refs = append(refs, rbac.SingleRequirement{Op: artifactrevision.ReadCredentialOperation(), ID: c.Runtime()})
	}
	return refs
}

func (w singleWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.owners(ctx, tx, []entity.ArtifactRevisionID{w.req.id})
}

func (w singleWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (applied, error) {
	return w.s.apply(ctx, tx, w.req)
}

// bulkWrite is the write of PartialBulkImport and PartialBulkCleanup.
type bulkWrite struct {
	s    *Store
	op   rbac.BulkOp
	ids  []entity.ArtifactRevisionID
	reqs map[entity.ArtifactRevisionID]request
}

func (w *bulkWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: w.op, Kind: rbac.BulkFieldOwners}
}

func (w *bulkWrite) Items() []entity.ArtifactRevisionID { return w.ids }

// OrderByID runs the revisions in the order of their ids, the order the worker locks them in,
// which is not rerun. An import locks the artifact FOR SHARE, so it may deadlock with a write of
// artifacts; the write the database ends runs again.
func (*bulkWrite) OrderByID() {}

func (*bulkWrite) Targets(entity.ArtifactRevisionID) []entity.RuntimeID { return nil }

func (w *bulkWrite) FieldOwners(ctx context.Context, tx pgx.Tx, items []entity.ArtifactRevisionID) ([]entity.RuntimeID, error) {
	return w.s.owners(ctx, tx, items)
}

func (w *bulkWrite) Write(ctx context.Context, tx pgx.Tx, id entity.ArtifactRevisionID) (applied, error) {
	return w.s.apply(ctx, tx, w.reqs[id])
}

// owners is the artifact of each id in order, the zero entity.RuntimeID for a row that does
// not exist.
func (s *Store) owners(ctx context.Context, tx pgx.Tx, ids []entity.ArtifactRevisionID) ([]entity.RuntimeID, error) {
	rows, err := s.q.ListRevisionOwners(ctx, tx, uuids(ids))
	if err != nil {
		return nil, db.TranslateError(err, artifactrevision.Type(), errcode.Update)
	}
	of := make(map[uuid.UUID]entity.ArtifactID, len(rows))
	for _, r := range rows {
		of[r.ID] = r.ArtifactID
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		if a, ok := of[id.UUID()]; ok {
			out[i] = a.Runtime()
		}
	}
	return out, nil
}

// apply locks the revision, checks the rules of the action and writes the change with its
// history row.
func (s *Store) apply(ctx context.Context, tx pgx.Tx, req request) (applied, error) {
	op := errcode.Update
	locked, found, err := db.Optional(s.q.LockArtifactRevision(ctx, tx, req.id.UUID()))
	if err != nil {
		return applied{}, db.TranslateError(err, artifactrevision.Type(), op)
	}
	if !found {
		return applied{}, errcode.NewField(artifactrevision.OwnerType(), "revision", op, errcode.NotFound)
	}
	cur := toRevision(sqlgen.GetArtifactRevisionRow(locked))
	switch req.action {
	case artifactrevision.ActionImport:
		return s.requestImport(ctx, tx, cur, req.in)
	case artifactrevision.ActionCancel:
		if err := artifactrevision.CheckCancel(cur); err != nil {
			return applied{}, err
		}
		if cur.State == artifactrevision.StateScanned {
			return s.setDesired(ctx, tx, cur, artifactrevision.NoRequest)
		}
		return s.setDesired(ctx, tx, cur, artifactrevision.DesiredScanned)
	case artifactrevision.ActionCleanup:
		if err := artifactrevision.CheckCleanup(cur); err != nil {
			return applied{}, err
		}
		return s.setDesired(ctx, tx, cur, artifactrevision.DesiredScanned)
	case artifactrevision.ActionApprove:
		return s.decide(ctx, tx, cur, decision{to: artifactrevision.StateAvailable, phase: artifactrevision.PhaseApprove})
	case artifactrevision.ActionReject:
		return s.decide(ctx, tx, cur, decision{to: artifactrevision.StateRejected, phase: artifactrevision.PhaseReject})
	}
	return applied{}, errcode.NewField(artifactrevision.OwnerType(), "revision", op, errcode.Internal).WithMsg("unknown action")
}

func (s *Store) requestImport(ctx context.Context, tx pgx.Tx, cur artifactrevision.Revision, in artifactrevision.ImportInput) (applied, error) {
	if err := in.Validate(); err != nil {
		return applied{}, err
	}
	state, err := s.q.GetArtifactState(ctx, tx, cur.ArtifactID)
	if err != nil {
		return applied{}, db.TranslateError(err, artifact.Type(), errcode.Update)
	}
	decision, err := artifactrevision.CheckImport(cur, lifecycle.State(state) == lifecycle.StateReady, in.Force)
	if err != nil {
		return applied{}, err
	}
	if decision == artifactrevision.ImportKeep {
		return applied{value: cur}, nil
	}
	if err := s.checkCredential(ctx, tx, cur.ID, in.CredentialID); err != nil {
		return applied{}, err
	}
	p := sqlgen.RequestImportParams{ID: cur.ID.UUID(), ImportID: uuid.Must(uuid.NewV7()), ImportCredentialID: in.CredentialID}
	if in.StoragePrefix != nil {
		p.StoragePrefix = pgtype.Text{String: *in.StoragePrefix, Valid: true}
	}
	var defaultNS *entity.StorageNamespaceID
	if in.TargetVFolderID == nil {
		ns, found, err := db.Optional(s.q.GetDefaultStorageNamespace(ctx, tx))
		if err != nil {
			return applied{}, db.TranslateError(err, artifactrevision.Type(), errcode.Update)
		}
		if found {
			defaultNS = &ns
		}
	}
	place, err := artifactrevision.PlaceImport(in.TargetVFolderID != nil, in.TargetVFolderID, defaultNS)
	if err != nil {
		return applied{}, err
	}
	p.TargetVfolderID, p.StorageNamespaceID = place.VFolderID, place.StorageNamespaceID
	got, err := s.q.RequestImport(ctx, tx, p)
	if err != nil {
		return applied{}, db.TranslateError(err, artifactrevision.Type(), errcode.Update)
	}
	v := toRevision(sqlgen.GetArtifactRevisionRow(got))
	target := artifactrevision.Target(v.ID)
	if err := s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredState(artifactrevision.DesiredAvailable),
	}); err != nil {
		return applied{}, err
	}
	if cur.State != artifactrevision.StateScanned {
		err = s.history.RecordState(ctx, tx, history.StateChange{
			Target: target, From: lifecycle.State(cur.State), To: lifecycle.State(artifactrevision.StateScanned), Phase: artifactrevision.PhaseRequestImport,
		})
	}
	return applied{value: v, changed: true}, err
}

// checkCredential checks that the credential an import names is one the entity extension of
// the registry type takes. nil is the credential of the registry, which has been checked.
func (s *Store) checkCredential(ctx context.Context, tx pgx.Tx, id entity.ArtifactRevisionID, named *entity.CredentialID) error {
	if named == nil {
		return nil
	}
	typ, err := s.q.GetRevisionRegistryType(ctx, tx, id.UUID())
	if err != nil {
		return db.TranslateError(err, artifactrevision.Type(), errcode.Update)
	}
	ext, ok := s.exts.Get(entityext.Name(typ))
	if !ok {
		return errcode.NewEntity(artifactrevision.Type(), errcode.Update, errcode.InvalidInput).WithMsg(fmt.Sprintf("unknown artifact registry type %q", typ))
	}
	c, err := s.q.GetCredentialType(ctx, tx, *named)
	if err != nil {
		return db.TranslateError(err, entity.CredentialKind{}.Type(), errcode.Update)
	}
	if err := credential.CheckCredentialLinkable(errcode.Update, lifecycle.State(c.State), lifecycle.DesiredState(c.DesiredState.String)); err != nil {
		return err
	}
	return artifactregistry.CheckCredential(errcode.Update, typ, ext.Spec, &c.Type)
}

// setDesired writes a new desired_state and records the change.
func (s *Store) setDesired(ctx context.Context, tx pgx.Tx, cur artifactrevision.Revision, to artifactrevision.DesiredState) (applied, error) {
	got, err := s.q.SetRevisionDesired(ctx, tx, sqlgen.SetRevisionDesiredParams{
		ID: cur.ID.UUID(), DesiredState: pgtype.Text{String: string(to), Valid: to != artifactrevision.NoRequest},
	})
	if err != nil {
		return applied{}, db.TranslateError(err, artifactrevision.Type(), errcode.Update)
	}
	err = s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: artifactrevision.Target(cur.ID),
		From:   lifecycle.DesiredState(cur.DesiredState),
		To:     lifecycle.DesiredState(to),
	})
	return applied{value: toRevision(sqlgen.GetArtifactRevisionRow(got)), changed: true}, err
}

// decision is the state an approval ends in and the phase it is recorded as.
type decision struct {
	to    artifactrevision.State
	phase string
}

// decide moves a revision that waits for approval to the state of d.
func (s *Store) decide(ctx context.Context, tx pgx.Tx, cur artifactrevision.Revision, d decision) (applied, error) {
	to, phase := d.to, d.phase
	if err := artifactrevision.CheckApproval(cur); err != nil {
		return applied{}, err
	}
	got, err := s.q.SetRevisionState(ctx, tx, sqlgen.SetRevisionStateParams{ID: cur.ID.UUID(), State: string(to)})
	if err != nil {
		return applied{}, db.TranslateError(err, artifactrevision.Type(), errcode.Update)
	}
	err = s.history.RecordState(ctx, tx, history.StateChange{
		Target: artifactrevision.Target(cur.ID), From: lifecycle.State(cur.State), To: lifecycle.State(to), Phase: phase,
	})
	return applied{value: toRevision(sqlgen.GetArtifactRevisionRow(got)), changed: false}, err
}
