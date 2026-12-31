package entitysharestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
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

// lockTarget keeps a purge of a deployment or ingress target from running while an offer of it
// is written, so the purge sees the share and removes it with its node. An ingress that is gone
// is not found, and one whose deletion is wanted is a conflict. Other targets take no lock.
func (s *Store) lockTarget(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) error {
	switch target.Type {
	case (entity.DeploymentKind{}).Type():
		_, err := s.q.LockSharedDeployment(ctx, tx, entity.NewID[entity.DeploymentKind](target.UUID))
		return db.TranslateError(err, entityshare.Type(), errcode.Create)
	case (ingress.Kind{}).Type():
		rows, err := s.q.LockSharedIngress(ctx, tx, entity.NewID[ingress.Kind](target.UUID))
		if err != nil {
			return db.TranslateError(err, entityshare.Type(), errcode.Create)
		}
		if len(rows) == 0 {
			return s.notFound(errcode.Create)
		}
		if rows[0] {
			return s.conflict(errcode.Create, "the deletion of the ingress is wanted")
		}
	}
	return nil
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
	if err := s.lockTarget(ctx, tx, in.Target); err != nil {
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
		if err := s.q.LockEmailKey(ctx, tx, user.EmailLockKey(*in.Recipient.Email)); err != nil {
			return nil, db.TranslateError(err, entityshare.Type(), errcode.Create)
		}
		rows, err = s.q.LockLiveShareOfEmail(ctx, tx, sqlgen.LockLiveShareOfEmailParams{
			RecipientEmail: *in.Recipient.Email, TargetType: string(in.Target.Type), TargetID: in.Target.UUID,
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
	// byEmail lets the user with the email address of a share offered to an address answer it.
	byEmail bool
}

func accept() transition {
	return transition{"accept_entity_share", errcode.Update, entityshare.StatusPending, entityshare.StatusAccepted, effectShare, true, true}
}

func reject() transition {
	return transition{"reject_entity_share", errcode.Update, entityshare.StatusPending, entityshare.StatusRejected, effectNone, true, true}
}

func leave() transition {
	return transition{"leave_entity_share", errcode.Update, entityshare.StatusAccepted, entityshare.StatusRevoked, effectUnshare, false, false}
}

func cancel() transition {
	return transition{"cancel_entity_share", errcode.SoftDelete, entityshare.StatusPending, entityshare.StatusCanceled, effectNone, false, false}
}

func revoke() transition {
	return transition{"revoke_entity_share", errcode.SoftDelete, entityshare.StatusAccepted, entityshare.StatusRevoked, effectUnshare, false, false}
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
// that changed in between is not answered. A share of another recipient is not found: the
// answer does not tell whether the share exists. A share offered to an email address is
// accepted and rejected by the acting user that is its recipient (SelectEmailRecipient), in
// its own scope; to any other user, and for a leave, it is not found, with no audit record,
// as a share that does not exist.
func (s *Store) respond(ctx context.Context, id entity.EntityShareID, t transition) (entityshare.EntityShare, error) {
	row, err := pipeline.ReadPublic(ctx, s.env, recipientRead{q: s.q, id: id})
	if err != nil {
		return entityshare.EntityShare{}, db.TranslateError(err, entityshare.Type(), t.code)
	}
	cur := shareOf(row)
	w := respondWrite{s: s, id: id, t: t}
	switch {
	case cur.Recipient != nil:
		w.recipient = *cur.Recipient
	case cur.RecipientEmail != nil && t.byEmail:
		u, ok := requestctx.ActingUser(ctx)
		if !ok {
			return entityshare.EntityShare{}, s.notFound(t.code)
		}
		is, err := pipeline.ReadPublic(ctx, s.env, emailRecipientRead{s: s, user: u.ID, email: *cur.RecipientEmail})
		if err != nil {
			return entityshare.EntityShare{}, db.TranslateError(err, entityshare.Type(), t.code)
		}
		if !is {
			return entityshare.EntityShare{}, s.notFound(t.code)
		}
		w.recipient, w.email = u.ID.Runtime(), cur.RecipientEmail
	default:
		return entityshare.EntityShare{}, s.notFound(t.code)
	}
	v, err := pipeline.Write(ctx, s.env, w)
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

// emailRecipientRead tells whether the user is the recipient of the email address.
type emailRecipientRead struct {
	s     *Store
	user  entity.UserID
	email string
}

func (emailRecipientRead) Operation() rbac.Operation { return entityshare.GetOperation().Operation }

func (emailRecipientRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r emailRecipientRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (bool, error) {
	return r.s.isEmailRecipient(ctx, tx, r.user, r.email)
}

func (s *Store) isEmailRecipient(ctx context.Context, tx pgx.Tx, user entity.UserID, email string) (bool, error) {
	rows, err := s.q.SelectEmailRecipient(ctx, tx, sqlgen.SelectEmailRecipientParams{ID: user, Email: email})
	return len(rows) > 0 && rows[0], err
}

// lockEmailRecipient takes the lock of the email address, which an offer to it and a first
// login with it take too, and the row of the account, so a change of its email or of its
// verification waits for this write. It then decides the recipient again.
func (s *Store) lockEmailRecipient(ctx context.Context, tx pgx.Tx, w respondWrite) error {
	uid, email, op := entity.NewID[entity.UserKind](w.recipient.UUID), *w.email, w.t.code
	if err := s.q.LockEmailKey(ctx, tx, user.EmailLockKey(email)); err != nil {
		return db.TranslateError(err, entityshare.Type(), op)
	}
	if _, err := s.q.LockUserRow(ctx, tx, uid); err != nil {
		return db.TranslateError(err, entityshare.Type(), op)
	}
	is, err := s.isEmailRecipient(ctx, tx, uid, email)
	if err != nil {
		return db.TranslateError(err, entityshare.Type(), op)
	}
	if !is {
		return s.notFound(op)
	}
	return nil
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
	// email is the address of a share offered to one; recipient is then the acting user.
	email *string
	t     transition
}

func (w respondWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: entityshare.RespondOperation(w.t.action), Scopes: []entity.RuntimeID{w.recipient}}
}

func (w respondWrite) AuditDetail() string { return "entity share " + w.id.String() }

func (w respondWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (entityshare.EntityShare, error) {
	if w.email != nil {
		if err := w.s.lockEmailRecipient(ctx, tx, w); err != nil {
			return entityshare.EntityShare{}, err
		}
	}
	v, err := w.s.apply(ctx, tx, answer{id: w.id, t: w.t, recipient: &w.recipient, byEmail: w.email != nil})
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
	// byEmail says the recipient was decided by the email address of the share.
	byEmail bool
}

// addressedTo reports whether the share is addressed to the recipient of the answer. A share
// that names no recipient is, when the recipient was decided by its address.
func (a answer) addressedTo(v entityshare.EntityShare) bool {
	if v.Recipient != nil {
		return *v.Recipient == *a.recipient
	}
	return a.byEmail && v.RecipientEmail != nil
}

// apply locks the share, checks its status, sets the new status and writes the edge of the
// permission graph. A recipient that is given must be the one of the share. An accept of a
// share offered to an email address makes it the share of the user.
func (s *Store) apply(ctx context.Context, tx pgx.Tx, a answer) (entityshare.EntityShare, error) {
	id, t, recipient := a.id, a.t, a.recipient
	row, err := s.q.LockEntityShare(ctx, tx, id)
	if err != nil {
		return entityshare.EntityShare{}, db.TranslateError(err, entityshare.Type(), t.code)
	}
	cur := shareOf(row)
	if recipient != nil && !a.addressedTo(cur) {
		return entityshare.EntityShare{}, s.notFound(t.code)
	}
	if cur.Status != t.from {
		return entityshare.EntityShare{}, s.conflict(t.code, "the share is "+string(cur.Status)+", not "+string(t.from))
	}
	if t.live && cur.Expired(s.now()) {
		return entityshare.EntityShare{}, s.conflict(t.code, "the offer has expired")
	}
	if cur.Recipient == nil && recipient != nil && t.effect == effectShare {
		cur, err = s.claim(ctx, tx, cur, a)
		if err != nil {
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

// claim names the user that accepts as the recipient of a share offered to an email address
// and drops the address. A user that owns the target, or has an accepted share of it or a
// pending one within its time, is a conflict. A pending share of the user past its expiry is
// canceled first: it holds the one live share of the user and the target.
func (s *Store) claim(ctx context.Context, tx pgx.Tx, cur entityshare.EntityShare, a answer) (entityshare.EntityShare, error) {
	user, code := *a.recipient, a.t.code
	scope, err := s.graphScope(ctx, tx, user, code)
	if err != nil {
		return cur, err
	}
	owns, err := s.lockOwnEdge(ctx, tx, scope, cur.Target)
	if err != nil {
		return cur, err
	}
	if owns {
		return cur, s.conflict(code, "the recipient already owns the target")
	}
	const shared = "the recipient already has a share of the target"
	live, err := s.q.LockLiveShareOfRecipient(ctx, tx, sqlgen.LockLiveShareOfRecipientParams{
		RecipientType: textValue(string(user.Type)), RecipientID: nullUUID(user.UUID),
		TargetType: string(cur.Target.Type), TargetID: cur.Target.UUID,
	})
	if err != nil {
		return cur, db.TranslateError(err, entityshare.Type(), code)
	}
	for _, r := range live {
		old := shareOf(r)
		if !old.Expired(s.now()) {
			return cur, s.conflict(code, shared)
		}
		if _, err := s.q.SetEntityShareStatus(ctx, tx, sqlgen.SetEntityShareStatusParams{ID: old.ID, Status: string(entityshare.StatusCanceled)}); err != nil {
			return cur, db.TranslateError(err, entityshare.Type(), code)
		}
	}
	row, err := s.q.ClaimEntityShare(ctx, tx, sqlgen.ClaimEntityShareParams{ID: cur.ID, UserID: user.UUID})
	if db.UniqueViolated(err) {
		// An offer to the user that commits meanwhile.
		return cur, s.conflict(code, shared)
	}
	if err != nil {
		return cur, db.TranslateError(err, entityshare.Type(), code)
	}
	return shareOf(row), nil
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
