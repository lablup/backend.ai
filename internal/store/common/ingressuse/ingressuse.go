package ingressuse

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

const (
	// lockPrefix and the purpose name the advisory lock of the default mark of a purpose.
	lockPrefix = "ingress_gateway_group_default:"
	// authenticated is the purpose of the group a new domain or project is linked to.
	authenticated = "authenticated"
	// groupType is the entity type of an ingress gateway group.
	groupType entity.Type = "ingress_gateway_group"
)

// Writer reads and locks the default ingress gateway groups. Build it with New.
type Writer struct{ q *sqlgen.Queries }

// New returns the Writer.
func New() *Writer { return &Writer{q: sqlgen.New()} }

// LockDefault takes the lock of the default mark of the purpose until the end of the
// transaction, for a write that moves the mark. A write takes it before the lock of any group.
func (w *Writer) LockDefault(ctx context.Context, tx pgx.Tx, purpose string) error {
	return w.q.LockDefaultExclusive(ctx, tx, lockPrefix+purpose)
}

// Default returns the default group of the purpose. It takes the lock of the default mark
// shared, so a caller takes it before the lock of any group. It is false when there is none.
func (w *Writer) Default(ctx context.Context, tx pgx.Tx, purpose string) (uuid.UUID, bool, error) {
	if err := w.q.LockDefaultShared(ctx, tx, lockPrefix+purpose); err != nil {
		return uuid.Nil, false, err
	}
	// A statement after the lock sees the default the writer that held it committed.
	return Current(ctx, tx, purpose)
}

// Current is Default without the lock, for a reader that writes nothing.
func Current(ctx context.Context, tx pgx.Tx, purpose string) (uuid.UUID, bool, error) {
	return db.Optional(sqlgen.New().GetDefaultGroup(ctx, tx, purpose))
}

// DefaultFor returns the relation that lets holder, a domain or a project, use the default
// authenticated group, for row.LinkCreated. It is false when there is no such group.
func (w *Writer) DefaultFor(ctx context.Context, tx pgx.Tx, holder entity.RuntimeID) (*Relation, bool, error) {
	group, found, err := w.Default(ctx, tx, authenticated)
	if err != nil {
		return nil, false, db.TranslateError(err, holder.Type, errcode.Create)
	}
	if !found {
		return nil, false, nil
	}
	return w.Relation(group, holder), true, nil
}

// LockGroup locks the group of a relation that is linked or unlinked until the end of the
// transaction and reports whether there is such a group.
func (w *Writer) LockGroup(ctx context.Context, tx pgx.Tx, group uuid.UUID) (bool, error) {
	_, found, err := db.Optional(w.q.LockRelationGroup(ctx, tx, group))
	return found, err
}

// Relation returns the relation that lets holder, a domain or a project, use group.
func (w *Writer) Relation(group uuid.UUID, holder entity.RuntimeID) *Relation {
	return &Relation{q: w.q, group: group, holder: holder}
}

// Relation is the row.RelationCreator and the row.RelationPurger of one row of
// entity_ingress_gateway_group_relations. The holder is the scope and the group the target.
type Relation struct {
	q      *sqlgen.Queries
	group  uuid.UUID
	holder entity.RuntimeID
}

// InsertRelation writes the row and reports whether it wrote one.
func (r *Relation) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := r.q.InsertRelation(ctx, tx, sqlgen.InsertRelationParams{
		IngressGatewayGroupID: r.group, EntityType: string(r.holder.Type), EntityID: r.holder.UUID,
	})
	if err != nil {
		return false, db.TranslateError(err, r.holder.Type, errcode.Create)
	}
	return n == 1, nil
}

// Exists reports whether the row is there.
func (r *Relation) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	found, err := r.q.HasRelation(ctx, tx, sqlgen.HasRelationParams{
		IngressGatewayGroupID: r.group, EntityType: string(r.holder.Type), EntityID: r.holder.UUID,
	})
	if err != nil {
		return false, db.TranslateError(err, r.holder.Type, errcode.Read)
	}
	return found, nil
}

// PurgeRelation deletes the row and reports whether it deleted one.
func (r *Relation) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := r.q.DeleteRelation(ctx, tx, sqlgen.DeleteRelationParams{
		IngressGatewayGroupID: r.group, EntityType: string(r.holder.Type), EntityID: r.holder.UUID,
	})
	if err != nil {
		return false, db.TranslateError(err, r.holder.Type, errcode.Purge)
	}
	return n == 1, nil
}

// Conflicts returns none: the frontends of the group stay.
func (*Relation) Conflicts() []row.Conflict { return nil }

// Pair returns the holder as the scope and the group as the target.
func (r *Relation) Pair() row.Pair {
	return row.Pair{Scope: r.holder, Target: entity.RuntimeID{Type: groupType, UUID: r.group}}
}

// Preconditions returns none.
func (*Relation) Preconditions() []row.Precondition { return nil }
