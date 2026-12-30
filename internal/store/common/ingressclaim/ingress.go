package ingressclaim

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// ingressType is the entity type of an ingress.
const ingressType entity.Type = "ingress"

// DeleteIngresses deletes the ingresses of the targets of one type with their backends, their
// permission graph rows and their shares. A target keeps its node until then. The frontends are
// deleted before: an ingress that has one is a conflict.
func (w *Writer) DeleteIngresses(ctx context.Context, tx pgx.Tx, typ entity.Type, targets []uuid.UUID) error {
	ids, err := w.q.ListClaimTargetIngresses(ctx, tx, sqlgen.ListClaimTargetIngressesParams{EntityType: string(typ), EntityIds: targets})
	if err != nil {
		return db.TranslateError(err, typ, errcode.Purge)
	}
	return w.purgeIngresses(ctx, tx, ids)
}

// ReleaseTarget gives up the addresses of a target that ends. Every frontend becomes releasing
// and keeps its name and port until the worker has closed it, and every ingress is wanted
// purged: one with no frontend goes now, another with its last frontend (RemoveReleased). The
// caller holds the row lock of the target. A target with no address is left as it is.
func (w *Writer) ReleaseTarget(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) error {
	claim := Input{Target: target, op: errcode.Update}
	groups, err := w.q.ListClaimTargetGroups(ctx, tx, sqlgen.ListClaimTargetGroupsParams{
		EntityType: string(target.Type), EntityID: target.UUID,
	})
	if err != nil {
		return translate(err, claim)
	}
	if _, err := w.lockGroups(ctx, tx, groups); err != nil {
		return translate(err, claim)
	}
	release := sqlgen.ReleaseClaimTargetFrontendsParams{EntityType: string(target.Type), EntityID: target.UUID}
	if err := w.q.ReleaseClaimTargetFrontends(ctx, tx, release); err != nil {
		return translate(err, claim)
	}
	ids, err := w.q.ListClaimTargetIngresses(ctx, tx, sqlgen.ListClaimTargetIngressesParams{
		EntityType: string(target.Type), EntityIds: []uuid.UUID{target.UUID},
	})
	if err != nil {
		return translate(err, claim)
	}
	if err := w.q.MarkClaimIngressesPurged(ctx, tx, ids); err != nil {
		return translate(err, claim)
	}
	empty, err := w.q.ListEmptyClaimIngresses(ctx, tx, ids)
	if err != nil {
		return translate(err, claim)
	}
	return w.purgeIngresses(ctx, tx, empty)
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
