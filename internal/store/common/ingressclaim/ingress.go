package ingressclaim

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// ingressType is the entity type of an ingress.
const ingressType entity.Type = "ingress"

// frontendType is the target type of the runtime objects of an ingress frontend.
const frontendType entity.Type = "ingress_frontend"

// DeleteIngresses deletes the ingresses of the targets of one type with their backends, their
// permission graph rows and their shares. A target keeps its node until then. The frontends are
// deleted before: an ingress that has one is a conflict. The purges are recorded with the actor
// of the context.
func (w *Writer) DeleteIngresses(ctx context.Context, tx pgx.Tx, typ entity.Type, targets []uuid.UUID) error {
	ids, err := w.q.ListClaimTargetIngresses(ctx, tx, sqlgen.ListClaimTargetIngressesParams{EntityType: string(typ), EntityIds: targets})
	if err != nil {
		return db.TranslateError(err, typ, errcode.Purge)
	}
	if err := w.purgeIngresses(ctx, tx, ids); err != nil {
		return err
	}
	return recordPurged(ctx, tx, w.history, ids)
}

// Backend is the backend of one ingress of a target.
type Backend struct {
	// Port is the port of a deployment. Nil is the first port of each revision.
	Port *int32
	// Addressed reports a frontend that is not being released.
	Addressed bool
}

// Backends returns the backends of the ingresses of the target, those of an ingress whose
// deletion is wanted left out, in the order of their ports, the first port first. It takes no
// lock: the caller holds the row lock of the target, which every write of its frontends holds.
func (w *Writer) Backends(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) ([]Backend, error) {
	rows, err := w.q.ListClaimTargetBackends(ctx, tx, sqlgen.ListClaimTargetBackendsParams{
		EntityType: string(target.Type), EntityID: target.UUID,
	})
	if err != nil {
		return nil, db.TranslateError(err, target.Type, errcode.Read)
	}
	out := make([]Backend, len(rows))
	for i, r := range rows {
		out[i] = Backend{Addressed: r.Addressed}
		if r.Port.Valid {
			out[i].Port = &r.Port.Int32
		}
	}
	return out, nil
}

// Released is what ReleaseTarget changed of the ingresses, for the history (RecordRelease).
type Released struct {
	// Requested are those newly wanted purged, the removed ones included.
	Requested []uuid.UUID
	// Removed are those deleted at once.
	Removed []uuid.UUID
	// Pended reports that ReleaseIngress left a write to the Machine of the target.
	Pended bool
}

// RecordRelease writes the history of a release with the actor of the context: the request of
// each ingress and then the purge of each removed one.
func RecordRelease(ctx context.Context, tx pgx.Tx, w *history.Writer, r Released) error {
	for _, id := range r.Requested {
		err := w.RecordDesiredState(ctx, tx, history.DesiredStateChange{
			Target: ingressID(id), From: lifecycle.NoRequest, To: lifecycle.DesiredPurged,
		})
		if err != nil {
			return err
		}
	}
	return recordPurged(ctx, tx, w, r.Removed)
}

// recordPurged writes the completion of the purge of each ingress (BEP-1095).
func recordPurged(ctx context.Context, tx pgx.Tx, w *history.Writer, ids []uuid.UUID) error {
	changes := history.Changes{}
	for _, id := range ids {
		changes.States = append(changes.States, history.StateChange{
			Target: ingressID(id), From: lifecycle.StatePurging, To: lifecycle.State(lifecycle.DesiredPurged),
		})
	}
	return w.Record(ctx, tx, changes)
}

// ReleaseTarget gives up the addresses of a target that ends. Every frontend becomes releasing
// and keeps its name and port until the worker has closed it, and every ingress is wanted
// purged: one with no frontend goes now, another with its last frontend (RemoveReleased). The
// caller holds the row lock of the target and records what is returned. A target with no
// address is left as it is.
func (w *Writer) ReleaseTarget(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) (Released, error) {
	var none Released
	claim := Input{Target: target, op: errcode.Update}
	groups, err := w.q.ListClaimTargetGroups(ctx, tx, sqlgen.ListClaimTargetGroupsParams{
		EntityType: string(target.Type), EntityID: target.UUID,
	})
	if err != nil {
		return none, translate(err, claim)
	}
	if _, err := w.lockGroups(ctx, tx, groups); err != nil {
		return none, translate(err, claim)
	}
	release := sqlgen.ReleaseClaimTargetFrontendsParams{EntityType: string(target.Type), EntityID: target.UUID}
	if err := w.q.ReleaseClaimTargetFrontends(ctx, tx, release); err != nil {
		return none, translate(err, claim)
	}
	ids, err := w.q.ListClaimTargetIngresses(ctx, tx, sqlgen.ListClaimTargetIngressesParams{
		EntityType: string(target.Type), EntityIds: []uuid.UUID{target.UUID},
	})
	if err != nil {
		return none, translate(err, claim)
	}
	return w.wantPurged(ctx, tx, claim, ids)
}

// wantPurged records that the ingresses are wanted purged and deletes those with no frontend.
func (w *Writer) wantPurged(ctx context.Context, tx pgx.Tx, claim Input, ids []uuid.UUID) (Released, error) {
	var none Released
	requested, err := w.q.MarkClaimIngressesPurged(ctx, tx, ids)
	if err != nil {
		return none, translate(err, claim)
	}
	empty, err := w.q.ListEmptyClaimIngresses(ctx, tx, ids)
	if err != nil {
		return none, translate(err, claim)
	}
	if err := w.purgeIngresses(ctx, tx, empty); err != nil {
		return none, err
	}
	return Released{Requested: requested, Removed: empty}, nil
}

// createIngress writes the ingress of the target of in and returns its id.
func (w *Writer) createIngress(ctx context.Context, tx pgx.Tx, in Input) (uuid.UUID, error) {
	scopes, err := w.targetScopes(ctx, tx, in.Target)
	if err != nil {
		return uuid.Nil, err
	}
	createdIn := []entity.RuntimeID{{Type: entity.ProjectKind{}.Type(), UUID: scopes.ProjectID}}
	if scopes.UserID != uuid.Nil {
		createdIn = append(createdIn, entity.RuntimeID{Type: entity.UserKind{}.Type(), UUID: scopes.UserID})
	}
	return row.CreateIn(ctx, w.graph, tx, ingressCreator{w: w, in: in, createdIn: createdIn})
}

func (w *Writer) purgeIngresses(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	for _, id := range ids {
		if _, err := row.PurgeIn(ctx, w.graph, tx, ingressPurger{w: w, id: id}); err != nil {
			return err
		}
	}
	return nil
}

func ingressID(id uuid.UUID) entity.RuntimeID {
	return entity.RuntimeID{Type: ingressType, UUID: id}
}

// ingressCreator is the row.EntityCreator of an ingress.
type ingressCreator struct {
	w         *Writer
	in        Input
	createdIn []entity.RuntimeID
}

// Insert writes the row.
func (c ingressCreator) Insert(ctx context.Context, tx pgx.Tx) (uuid.UUID, error) {
	id, err := c.w.q.InsertClaimIngress(ctx, tx, sqlgen.InsertClaimIngressParams{
		EntityType: string(c.in.Target.Type), EntityID: c.in.Target.UUID,
	})
	if err != nil {
		return uuid.Nil, translate(err, c.in)
	}
	return id, nil
}

// Target is the graph key of the ingress.
func (ingressCreator) Target(id uuid.UUID) entity.RuntimeID { return ingressID(id) }

// CreatedIn is the project and the user of the target.
func (c ingressCreator) CreatedIn(uuid.UUID) []entity.RuntimeID { return c.createdIn }

// Preconditions is empty: Create has checked the target.
func (ingressCreator) Preconditions() []row.Precondition { return nil }

// ingressPurger is the row.Purger of an ingress.
type ingressPurger struct {
	w  *Writer
	id uuid.UUID
}

// Purge deletes the row, which takes its backend.
func (p ingressPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.w.q.DeleteClaimIngress(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, ingressType, errcode.Purge)
	}
	return n > 0, nil
}

// Target is the graph key of the ingress.
func (p ingressPurger) Target() entity.RuntimeID { return ingressID(p.id) }

// Guards is empty.
func (ingressPurger) Guards() []row.Guard { return nil }

// Conflicts is empty.
func (ingressPurger) Conflicts() []row.Conflict { return nil }
