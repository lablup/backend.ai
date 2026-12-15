package imagestore

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/image/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// updateSpec is the row.Updater of the fields an administrator edits. An image whose purge
// is requested is not updated: the statement skips it and the guard names the conflict.
type updateSpec struct {
	s  *Store
	id entity.ImageID
	in image.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[image.Image], error) {
	// The lock serializes the update with the other writes of the image, so the accelerators
	// are computed from the labels the statement updates.
	if _, found, err := db.Optional(u.s.q.LockImage(ctx, tx, u.id)); err != nil {
		return row.Updated[image.Image]{}, db.TranslateError(err, image.EntityType(), errcode.Update)
	} else if !found {
		return row.Updated[image.Image]{}, nil
	}
	cur, found, err := db.Optional(u.s.q.GetImage(ctx, tx, u.id))
	if err != nil {
		return row.Updated[image.Image]{}, db.TranslateError(err, image.EntityType(), errcode.Update)
	}
	if !found {
		return row.Updated[image.Image]{}, nil
	}
	p, err := u.params(cur)
	if err != nil {
		return row.Updated[image.Image]{}, err
	}
	_, found, err = db.Optional(u.s.q.UpdateImage(ctx, tx, p))
	if err != nil {
		return row.Updated[image.Image]{}, db.TranslateError(err, image.EntityType(), errcode.Update)
	}
	if !found {
		return row.Updated[image.Image]{}, nil
	}
	if limits, ok := u.in.ResourceLimits.Get(); ok {
		if err := u.replaceLimits(ctx, tx, limits); err != nil {
			return row.Updated[image.Image]{}, err
		}
	}
	img, err := u.s.get(ctx, tx, u.id, errcode.Update)
	if err != nil {
		return row.Updated[image.Image]{}, err
	}
	return row.Updated[image.Image]{Value: img, Change: row.Changed}, nil
}

// params are the arguments of the update statement. The accelerators follow the labels an
// administrator sets.
func (u updateSpec) params(cur sqlgen.GetImageRow) (sqlgen.UpdateImageParams, error) {
	p := sqlgen.UpdateImageParams{ID: u.id}
	if t, ok := u.in.Type.Get(); ok {
		p.Type = pgtype.Text{String: strings.ToUpper(string(t)), Valid: true}
	}
	overrides, ok := u.in.LabelOverrides.Get()
	if !ok {
		return p, nil
	}
	m := make(map[string]*string, len(overrides))
	for _, o := range overrides {
		m[o.Key] = o.Value
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return p, errcode.NewEntity(image.EntityType(), errcode.Update, errcode.Internal).Wrap(err)
	}
	p.LabelOverrides = raw
	labels, err := parseLabels(cur.Labels)
	if err != nil {
		return p, err
	}
	acc := image.AcceleratorsColumn(image.Accelerators(labels, overrides))
	p.Accelerators = pgtype.Text{String: acc, Valid: true}
	return p, nil
}

// limitRow is one element of the JSON array InsertImageLimits reads.
type limitRow struct {
	SlotName string `json:"slot_name"`
	Min      string `json:"min"`
	Max      string `json:"max"`
}

func (u updateSpec) replaceLimits(ctx context.Context, tx pgx.Tx, limits []image.ResourceLimit) error {
	if err := u.s.q.DeleteImageLimits(ctx, tx, u.id); err != nil {
		return db.TranslateError(err, image.EntityType(), errcode.Update)
	}
	if len(limits) == 0 {
		return nil
	}
	rows := make([]limitRow, len(limits))
	for i, l := range limits {
		rows[i] = limitRow{SlotName: l.SlotName}
		if l.Min != nil {
			rows[i].Min = *l.Min
		}
		if l.Max != nil {
			rows[i].Max = *l.Max
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return errcode.NewEntity(image.EntityType(), errcode.Update, errcode.Internal).Wrap(err)
	}
	n, err := u.s.q.InsertImageLimits(ctx, tx, sqlgen.InsertImageLimitsParams{ImageID: u.id.UUID(), Limits: raw})
	if err != nil {
		return db.TranslateError(err, image.EntityType(), errcode.Update)
	}
	if int(n) != len(limits) {
		return image.UnknownResourceSlot()
	}
	return nil
}

func (u updateSpec) Guards() []row.Guard {
	return []row.Guard{notPurged{s: u.s, id: u.id, op: errcode.Update, conflict: image.Conflicts().Update()}}
}

// notPurged holds for an image whose purge is neither requested nor under way, and for a row
// that does not exist.
type notPurged struct {
	s        *Store
	id       entity.ImageID
	op       errcode.Operation
	conflict error
}

func (g notPurged) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.s.q.LockImage(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, image.EntityType(), g.op)
	}
	return !found || (cur.DesiredState.String == "" && lifecycle.State(cur.State) != lifecycle.StatePurging), nil
}

func (g notPurged) Err() error { return g.conflict }

// namespaceReady holds for an image whose container registry namespace is ready, and for a
// row that does not exist.
type namespaceReady struct {
	s  *Store
	id entity.ImageID
}

func (g namespaceReady) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	ready, found, err := db.Optional(g.s.q.NamespaceIsReady(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, image.EntityType(), errcode.Restore)
	}
	return !found || ready, nil
}

func (namespaceReady) Err() error { return image.NamespaceNotReady() }

// purgeAccepted holds for a soft deleted image, and for a row that does not exist.
type purgeAccepted struct {
	s  *Store
	id entity.ImageID
}

func (g purgeAccepted) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.s.q.LockImage(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, image.EntityType(), errcode.Purge)
	}
	return !found || lifecycle.State(cur.State) == lifecycle.StateDeleted, nil
}

func (purgeAccepted) Err() error { return image.Conflicts().Purge() }

// lifetimeSpec is the row.Updater of a soft delete, a restore or a purge request: one guarded
// statement that changes the state or the request. An image that already holds the asked
// value is returned as it is, Unchanged.
type lifetimeSpec struct {
	s         *Store
	id        entity.ImageID
	op        errcode.Operation
	statement lifetimeStatement
	guards    []row.Guard
}

// lifetimeStatement is the statement of one lifetime request and the value that needs no
// change.
type lifetimeStatement interface {
	change(ctx context.Context, tx pgx.Tx, s *Store, id entity.ImageID) (entity.ImageID, error)
	already(cur image.Image) bool
}

func (l lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[image.Image], error) {
	// The row lock serializes the lifetime requests of one image: the statement and the
	// decision below see the state the request that held the lock left.
	if _, found, err := db.Optional(l.s.q.LockImage(ctx, tx, l.id)); err != nil {
		return row.Updated[image.Image]{}, db.TranslateError(err, image.EntityType(), l.op)
	} else if !found {
		return row.Updated[image.Image]{}, nil
	}
	cur, err := l.s.get(ctx, tx, l.id, l.op)
	if err != nil {
		return row.Updated[image.Image]{}, err
	}
	if l.statement.already(cur) {
		return row.Updated[image.Image]{Value: cur, Change: row.Unchanged}, nil
	}
	_, found, err := db.Optional(l.statement.change(ctx, tx, l.s, l.id))
	if err != nil {
		return row.Updated[image.Image]{}, db.TranslateError(err, image.EntityType(), l.op)
	}
	if !found {
		// The row exists in a state the statement does not accept: the conflict of the
		// first guard that fails, not a miss.
		for _, g := range l.guards {
			ok, err := g.Passes(ctx, tx)
			if err != nil {
				return row.Updated[image.Image]{}, err
			}
			if !ok {
				return row.Updated[image.Image]{}, g.Err()
			}
		}
		return row.Updated[image.Image]{}, l.guards[0].Err()
	}
	img, err := l.s.get(ctx, tx, l.id, l.op)
	if err != nil {
		return row.Updated[image.Image]{}, err
	}
	return row.Updated[image.Image]{Value: img, Change: row.Changed}, nil
}

func (l lifetimeSpec) Guards() []row.Guard { return l.guards }

// softDeleteStatement changes state to deleted; a deleted image with no request needs no change.
type softDeleteStatement struct{}

func (softDeleteStatement) change(ctx context.Context, tx pgx.Tx, s *Store, id entity.ImageID) (entity.ImageID, error) {
	return s.q.SoftDeleteImage(ctx, tx, id)
}

func (softDeleteStatement) already(cur image.Image) bool {
	return cur.State == lifecycle.StateDeleted && cur.DesiredState == lifecycle.NoRequest
}

// restoreStatement changes state to ready; a ready image needs no change.
type restoreStatement struct{}

func (restoreStatement) change(ctx context.Context, tx pgx.Tx, s *Store, id entity.ImageID) (entity.ImageID, error) {
	// A share lock on the namespace keeps its state while the image is restored.
	if _, err := s.q.NamespaceIsReady(ctx, tx, id); err != nil {
		return entity.ImageID{}, err
	}
	return s.q.RestoreImage(ctx, tx, id)
}

func (restoreStatement) already(cur image.Image) bool { return cur.State == lifecycle.StateReady }

// purgeRequestStatement changes desired_state to purged; an image whose purge is requested
// needs no change.
type purgeRequestStatement struct{}

func (purgeRequestStatement) change(ctx context.Context, tx pgx.Tx, s *Store, id entity.ImageID) (entity.ImageID, error) {
	// A deployment revision preset refers to the image with a restricting foreign key, so the
	// worker could never delete it. The row lock of the request is held here.
	used, err := s.q.ImageUsedByPreset(ctx, tx, id)
	if err != nil {
		return entity.ImageID{}, err
	}
	if used {
		return entity.ImageID{}, image.UsedByPreset()
	}
	return s.q.RequestPurgeImage(ctx, tx, id)
}

func (purgeRequestStatement) already(cur image.Image) bool {
	return cur.DesiredState == lifecycle.DesiredPurged
}
