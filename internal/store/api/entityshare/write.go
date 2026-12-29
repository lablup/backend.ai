package entitysharestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/entityshare/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func (s *Store) conflict(op errcode.Operation, msg string) error {
	return errcode.NewEntity(entityshare.Type(), op, errcode.Conflict).WithMsg(msg)
}

func (s *Store) invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(entityshare.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func (s *Store) notFound(op errcode.Operation) error {
	return errcode.NewEntity(entityshare.Type(), op, errcode.NotFound)
}

// refuseOwned refuses a share of a deployment that a model deployment owns: its permission is
// decided by the model deployment (internal/store/KNOWLEDGE.md), so such a share would give
// nothing.
func (s *Store) refuseOwned(ctx context.Context, tx pgx.Tx, target entity.RuntimeID, op errcode.Operation) error {
	if target.Type != (entity.DeploymentKind{}).Type() {
		return nil
	}
	owned, err := s.q.SelectModelDeploymentExists(ctx, tx, entity.NewID[modeldeployment.Kind](target.UUID))
	if err != nil {
		return db.TranslateError(err, entityshare.Type(), op)
	}
	if owned {
		return s.invalid(op, "a model deployment owns this deployment; share the model_deployment of the same id")
	}
	return nil
}

// lockDeployment keeps a deployment target from being migrated while an offer of it is written,
// so the ownership read after it holds until the commit. Other targets take no lock.
func (s *Store) lockDeployment(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) error {
	if target.Type != (entity.DeploymentKind{}).Type() {
		return nil
	}
	_, err := s.q.LockSharedDeployment(ctx, tx, entity.NewID[entity.DeploymentKind](target.UUID))
	return db.TranslateError(err, entityshare.Type(), errcode.Create)
}

// capOrFull is the mask the graph edge of a share takes: every operation when the share has no cap.
func capOrFull(c *rbac.Permission) rbac.Permission {
	if c == nil {
		return rbac.PermissionFull()
	}
	return *c
}

// graphScope is the scope of the permission graph a share to the recipient is added to: the
// project of a project recipient, the personal project of a user recipient.
func (s *Store) graphScope(ctx context.Context, tx pgx.Tx, recipient entity.RuntimeID, op errcode.Operation) (entity.RuntimeID, error) {
	if recipient.Type != (entity.UserKind{}).Type() {
		return recipient, nil
	}
	uid := entity.NewID[entity.UserKind](recipient.UUID)
	pid, err := s.q.SelectPersonalProject(ctx, tx, &uid)
	if err == pgx.ErrNoRows {
		return entity.RuntimeID{}, errcode.NewEntity(entityshare.Type(), op, errcode.NotFound).WithMsg("the user has no personal project")
	}
	if err != nil {
		return entity.RuntimeID{}, db.TranslateError(err, entityshare.Type(), op)
	}
	return pid.Runtime(), nil
}

// Create offers a share. A live share of the same target and recipient is not duplicated: an
// offer that is pending gets the new cap, sharer and expiry, and one that is accepted gets the
// new cap on its edge of the permission graph at once. The gate is the CREATE of shares in the
// scope of the target.
func (s *Store) Create(ctx context.Context, in entityshare.CreateInput) (entityshare.EntityShare, error) {
	if err := in.Validate(); err != nil {
		return entityshare.EntityShare{}, err
	}
	return pipeline.Write(ctx, s.env, createWrite{s: s, in: in})
}

type createWrite struct {
	s  *Store
	in entityshare.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: entityshare.CreateOperation(), Scopes: []entity.RuntimeID{w.in.Target}}
}

func (w createWrite) AuditDetail() string {
	return "target " + string(w.in.Target.Type) + " " + w.in.Target.UUID.String()
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (entityshare.EntityShare, error) {
	v, err := w.create(ctx, tx)
	if err != nil {
		return entityshare.EntityShare{}, err
	}
	return w.s.named(ctx, tx, v)
}

func (w createWrite) create(ctx context.Context, tx pgx.Tx) (entityshare.EntityShare, error) {
	s, in := w.s, w.in
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return entityshare.EntityShare{}, errcode.NewEntity(entityshare.Type(), errcode.Create, errcode.Unauthorized).WithMsg("no acting user")
	}
	// Before the lock of a share, the order of a migration.
	if err := s.lockDeployment(ctx, tx, in.Target); err != nil {
		return entityshare.EntityShare{}, err
	}
	if err := s.refuseOwned(ctx, tx, in.Target, errcode.Create); err != nil {
		return entityshare.EntityShare{}, err
	}
	p, err := s.recipientOf(ctx, tx, in.Recipient)
	if err != nil {
		return entityshare.EntityShare{}, err
	}
	o := offer{in: in, sharer: actor.ID, parties: p}
	live, err := s.liveShare(ctx, tx, in, p.recipient)
	if err != nil {
		return entityshare.EntityShare{}, err
	}
	if len(live) > 0 {
		return s.replaceOffer(ctx, tx, live[0].ID, o)
	}
	if scope := p.scope; scope != nil {
		owns, err := s.owns(ctx, tx, *scope, in.Target)
		if err != nil {
			return entityshare.EntityShare{}, err
		}
		if owns {
			return entityshare.EntityShare{}, s.conflict(errcode.Create, "the recipient already owns the target")
		}
	}
	return s.insertOffer(ctx, tx, o)
}

// parties is the recipient entity of an offer and the scope of the permission graph the
// recipient takes the share in; an email address has neither.
type parties struct {
	recipient *entity.RuntimeID
	scope     *entity.RuntimeID
}

// recipientOf resolves the recipient of an offer to the entity the share is addressed to, and
// to the scope of the permission graph the share would be added to. An email address has
// neither.
func (s *Store) recipientOf(ctx context.Context, tx pgx.Tx, r entityshare.Recipient) (parties, error) {
	var rt entity.RuntimeID
	switch {
	case r.User != nil:
		rt = r.User.Runtime()
	case r.Project != nil:
		kind, err := s.q.SelectProjectType(ctx, tx, *r.Project)
		if err != nil {
			return parties{}, db.TranslateError(err, entityshare.Type(), errcode.Create)
		}
		if kind == "personal" {
			return parties{}, s.invalid(errcode.Create, "a personal project is addressed by its user")
		}
		rt = r.Project.Runtime()
	default:
		return parties{}, nil
	}
	if _, err := s.q.SelectEntityNode(ctx, tx, sqlgen.SelectEntityNodeParams{EntityType: string(rt.Type), EntityID: rt.UUID}); err != nil {
		return parties{}, db.TranslateError(err, entityshare.Type(), errcode.Create)
	}
	scope, err := s.graphScope(ctx, tx, rt, errcode.Create)
	if err != nil {
		return parties{}, err
	}
	return parties{recipient: &rt, scope: &scope}, nil
}

// liveShare locks the pending or accepted share of the target and the recipient.
func (s *Store) liveShare(ctx context.Context, tx pgx.Tx, in entityshare.CreateInput, recipient *entity.RuntimeID) ([]sqlgen.EntityShare, error) {
	var rows []sqlgen.EntityShare
	var err error
	if recipient != nil {
		rows, err = s.q.LockLiveShareOfRecipient(ctx, tx, sqlgen.LockLiveShareOfRecipientParams{
			RecipientType: textValue(string(recipient.Type)), RecipientID: nullUUID(recipient.UUID),
			TargetType: string(in.Target.Type), TargetID: in.Target.UUID,
		})
	} else {
		rows, err = s.q.LockLiveShareOfEmail(ctx, tx, sqlgen.LockLiveShareOfEmailParams{
			RecipientEmail: textValue(*in.Recipient.Email), TargetType: string(in.Target.Type), TargetID: in.Target.UUID,
		})
	}
	return rows, db.TranslateError(err, entityshare.Type(), errcode.Create)
}

// offer is an offer of a share with its sharer and its parties.
type offer struct {
	in     entityshare.CreateInput
	sharer entity.UserID
	parties
}

func (s *Store) replaceOffer(ctx context.Context, tx pgx.Tx, id entity.EntityShareID, o offer) (entityshare.EntityShare, error) {
	in, scope := o.in, o.scope
	row, err := s.q.ReplaceEntityShareOffer(ctx, tx, sqlgen.ReplaceEntityShareOfferParams{
		ID: id, SharerUserID: &o.sharer, PermissionCap: capValue(in.Cap), ExpiresAt: timeValue(in.ExpiresAt),
	})
	if err != nil {
		return entityshare.EntityShare{}, db.TranslateError(err, entityshare.Type(), errcode.Create)
	}
	if entityshare.Status(row.Status) != entityshare.StatusAccepted || scope == nil {
		return shareOf(row), nil
	}
	owns, err := s.lockOwnEdge(ctx, tx, *scope, in.Target)
	if err != nil {
		return entityshare.EntityShare{}, err
	}
	if !owns {
		link := graph.Link{Scope: *scope, Entity: in.Target}
		if err := s.graph.ResetShare(ctx, tx, link, capOrFull(in.Cap)); err != nil {
			return entityshare.EntityShare{}, err
		}
	}
	return shareOf(row), nil
}

// owns reports whether the scope owns the target: a share of an owned entity is not written to
// the graph, which would turn the own edge into a capped one.
// lockOwnEdge locks the (scope, target) edge so a concurrent change waits for this write.
func (s *Store) lockOwnEdge(ctx context.Context, tx pgx.Tx, scope, target entity.RuntimeID) (bool, error) {
	rows, err := s.q.LockOwnEdge(ctx, tx, sqlgen.LockOwnEdgeParams{
		ScopeType: string(scope.Type), ScopeID: scope.UUID, TargetType: string(target.Type), TargetID: target.UUID,
	})
	if err != nil {
		return false, db.TranslateError(err, entityshare.Type(), errcode.Create)
	}
	return len(rows) > 0 && rows[0].Valid && rows[0].Bool, nil
}

func (s *Store) owns(ctx context.Context, tx pgx.Tx, scope, target entity.RuntimeID) (bool, error) {
	owns, err := s.q.SelectOwnerOf(ctx, tx, sqlgen.SelectOwnerOfParams{
		ScopeType: string(scope.Type), ScopeID: scope.UUID, TargetType: string(target.Type), TargetID: target.UUID,
	})
	return owns, db.TranslateError(err, entityshare.Type(), errcode.Create)
}

func (s *Store) insertOffer(ctx context.Context, tx pgx.Tx, o offer) (entityshare.EntityShare, error) {
	in, recipient := o.in, o.recipient
	id, err := uuid.NewV7()
	if err != nil {
		return entityshare.EntityShare{}, err
	}
	p := sqlgen.InsertEntityShareParams{
		ID: entity.NewID[entity.EntityShareKind](id), SharerUserID: &o.sharer,
		TargetEntityType: string(in.Target.Type), TargetEntityID: in.Target.UUID,
		PermissionCap: capValue(in.Cap), ExpiresAt: timeValue(in.ExpiresAt),
	}
	if recipient != nil {
		p.RecipientEntityType, p.RecipientEntityID = textValue(string(recipient.Type)), nullUUID(recipient.UUID)
	} else {
		p.RecipientEmail = textValue(*in.Recipient.Email)
	}
	row, err := s.q.InsertEntityShare(ctx, tx, p)
	if err != nil {
		return entityshare.EntityShare{}, db.TranslateError(err, entityshare.Type(), errcode.Create)
	}
	if err := s.graph.ProvisionIn(ctx, tx, row.ID.Runtime(), []entity.RuntimeID{in.Target}); err != nil {
		return entityshare.EntityShare{}, err
	}
	return shareOf(row), nil
}

// effect is what a status change does to the permission graph.
type effect int

const (
	effectNone effect = iota
	effectShare
	effectUnshare
)

// transition is one answer or withdrawal of a share.
type transition struct {
	action string
	code   errcode.Operation
	from   entityshare.Status
	to     entityshare.Status
	effect effect
	// live needs the offer to be within its time.
	live bool
}

func accept() transition {
	return transition{"accept_entity_share", errcode.Update, entityshare.StatusPending, entityshare.StatusAccepted, effectShare, true}
}

func reject() transition {
	return transition{"reject_entity_share", errcode.Update, entityshare.StatusPending, entityshare.StatusRejected, effectNone, true}
}

func leave() transition {
	return transition{"leave_entity_share", errcode.Update, entityshare.StatusAccepted, entityshare.StatusRevoked, effectUnshare, false}
}

func cancel() transition {
	return transition{"cancel_entity_share", errcode.SoftDelete, entityshare.StatusPending, entityshare.StatusCanceled, effectNone, false}
}

func revoke() transition {
	return transition{"revoke_entity_share", errcode.SoftDelete, entityshare.StatusAccepted, entityshare.StatusRevoked, effectUnshare, false}
}

// Accept accepts an offer within its time: the target is added to the recipient scope as a
// share of the cap, and the status is accepted, in one transaction. The gate is the UPDATE of
// shares in the scope of the recipient.
func (s *Store) Accept(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error) {
	return s.respond(ctx, id, accept())
}

// Reject rejects an offer within its time. The gate is that of Accept.
func (s *Store) Reject(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error) {
	return s.respond(ctx, id, reject())
}

// Leave gives an accepted share back: the share edge goes and the status is revoked. The gate
// is that of Accept.
func (s *Store) Leave(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error) {
	return s.respond(ctx, id, leave())
}

// Cancel cancels a pending offer. The gate is the SOFT_DELETE of the share.
func (s *Store) Cancel(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error) {
	return pipeline.Write(ctx, s.env, withdrawWrite{s: s, id: id, t: cancel()})
}

// Revoke takes an accepted share back: the share edge goes and the status is revoked. The gate
// is the SOFT_DELETE of the share.
func (s *Store) Revoke(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error) {
	return pipeline.Write(ctx, s.env, withdrawWrite{s: s, id: id, t: revoke()})
}

// respond finds the recipient of the share, which names the scope the gate decides, and
// writes the transition. The recipient is read again under the lock of the write, so a share
// that changed in between is not answered. A share with no recipient entity, an offer to an
// email address, is not found, and so is a share of another recipient: the answer does not
// tell whether the share exists.
func (s *Store) respond(ctx context.Context, id entity.EntityShareID, t transition) (entityshare.EntityShare, error) {
	row, err := pipeline.ReadPublic(ctx, s.env, recipientRead{q: s.q, id: id})
	if err != nil {
		return entityshare.EntityShare{}, db.TranslateError(err, entityshare.Type(), t.code)
	}
	cur := shareOf(row)
	if cur.Recipient == nil {
		return entityshare.EntityShare{}, s.notFound(t.code)
	}
	v, err := pipeline.Write(ctx, s.env, respondWrite{s: s, id: id, recipient: *cur.Recipient, t: t})
	if refused(err) {
		return entityshare.EntityShare{}, s.notFound(t.code)
	}
	return v, err
}

// recipientRead reads a share before its write, to name the scope the gate decides.
type recipientRead struct {
	q  *sqlgen.Queries
	id entity.EntityShareID
}

func (recipientRead) Operation() rbac.Operation { return entityshare.GetOperation().Operation }

func (recipientRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r recipientRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (sqlgen.EntityShare, error) {
	return r.q.GetEntityShare(ctx, tx, r.id)
}

// refused reports whether err is the refusal the gate returns as it is.
func refused(err error) bool {
	e, ok := err.(*errcode.Error)
	return ok && e.Kind == errcode.Forbidden
}

type respondWrite struct {
	s         *Store
	id        entity.EntityShareID
	recipient entity.RuntimeID
	t         transition
}

func (w respondWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: entityshare.RespondOperation(w.t.action), Scopes: []entity.RuntimeID{w.recipient}}
}

func (w respondWrite) AuditDetail() string { return "entity share " + w.id.String() }

func (w respondWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (entityshare.EntityShare, error) {
	v, err := w.s.apply(ctx, tx, answer{id: w.id, t: w.t, recipient: &w.recipient})
	if err != nil {
		return entityshare.EntityShare{}, err
	}
	return w.s.named(ctx, tx, v)
}

type withdrawWrite struct {
	s  *Store
	id entity.EntityShareID
	t  transition
}

func (w withdrawWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: entityshare.WithdrawOperation(w.t.action), ID: w.id.Runtime()}
}

func (w withdrawWrite) AuditDetail() string { return "entity share " + w.id.String() }

func (w withdrawWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (entityshare.EntityShare, error) {
	v, err := w.s.apply(ctx, tx, answer{id: w.id, t: w.t})
	if err != nil {
		return entityshare.EntityShare{}, err
	}
	return w.s.named(ctx, tx, v)
}

// answer is the transition of one share; a recipient that is set must be the one of the share.
type answer struct {
	id        entity.EntityShareID
	t         transition
	recipient *entity.RuntimeID
}

// apply locks the share, checks its status, sets the new status and writes the edge of the
// permission graph. A recipient that is given must be the one of the share.
func (s *Store) apply(ctx context.Context, tx pgx.Tx, a answer) (entityshare.EntityShare, error) {
	id, t, recipient := a.id, a.t, a.recipient
	row, err := s.q.LockEntityShare(ctx, tx, id)
	if err != nil {
		return entityshare.EntityShare{}, db.TranslateError(err, entityshare.Type(), t.code)
	}
	cur := shareOf(row)
	if recipient != nil && (cur.Recipient == nil || *cur.Recipient != *recipient) {
		return entityshare.EntityShare{}, s.notFound(t.code)
	}
	if cur.Status != t.from {
		return entityshare.EntityShare{}, s.conflict(t.code, "the share is "+string(cur.Status)+", not "+string(t.from))
	}
	if t.live && cur.Expired(s.now()) {
		return entityshare.EntityShare{}, s.conflict(t.code, "the offer has expired")
	}
	if t.effect == effectShare {
		if err := s.refuseOwned(ctx, tx, cur.Target, t.code); err != nil {
			return entityshare.EntityShare{}, err
		}
	}
	got, err := s.q.SetEntityShareStatus(ctx, tx, sqlgen.SetEntityShareStatusParams{ID: id, Status: string(t.to)})
	if err != nil {
		return entityshare.EntityShare{}, db.TranslateError(err, entityshare.Type(), t.code)
	}
	if err := s.applyEffect(ctx, tx, cur, t); err != nil {
		return entityshare.EntityShare{}, err
	}
	return shareOf(got), nil
}

func (s *Store) applyEffect(ctx context.Context, tx pgx.Tx, cur entityshare.EntityShare, t transition) error {
	if t.effect == effectNone || cur.Recipient == nil {
		return nil
	}
	scope, err := s.graphScope(ctx, tx, *cur.Recipient, t.code)
	if err != nil {
		return err
	}
	link := graph.Link{Scope: scope, Entity: cur.Target}
	if t.effect == effectShare {
		return s.graph.WidenShare(ctx, tx, link, capOrFull(cur.Cap))
	}
	return s.graph.Unshare(ctx, tx, link)
}
