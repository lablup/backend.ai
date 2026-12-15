package entitylabelstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/entitylabel/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func fieldType() entity.Type { return entity.EntityLabelKind{}.FieldType() }

func labelID(id uuid.UUID) entity.EntityLabelID { return entity.NewFieldID[entity.EntityLabelKind](id) }

func toLabel(r sqlgen.EntityLabel) entitylabel.Label {
	return entitylabel.Label{
		ID:        labelID(r.ID),
		Owner:     entity.RuntimeID{Type: entity.Type(r.EntityType), UUID: r.EntityID},
		Key:       r.Key,
		Value:     r.Value,
		CreatedAt: r.CreatedAt.Time,
		UpdatedAt: r.UpdatedAt.Time,
	}
}

// Set gives the label of the target with the key the value: a key the target does not have is
// added, and one it has takes the value, and updated_at changes only when the value does. The
// gate is the UPDATE of the target. A target that does not exist is NotFound.
func (s *Store) Set(ctx context.Context, in entitylabel.SetInput) (entitylabel.Label, error) {
	if err := in.Validate(); err != nil {
		return entitylabel.Label{}, err
	}
	return pipeline.Write(ctx, s.env, setWrite{s: s, in: in})
}

// setWrite is the write of Set. The audit entry names the target and the key of the label: the
// id of the label is not known before the body, and the audit detail is read before it.
type setWrite struct {
	s  *Store
	in entitylabel.SetInput
}

func (w setWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: entitylabel.SetOperation(), ID: w.in.Target}
}

func (w setWrite) AuditDetail() string { return "label " + w.in.Key }

func (w setWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (entitylabel.Label, error) {
	return w.s.set(ctx, tx, w.in)
}

// set writes the label inside the transaction tx. The node of the target is read with FOR KEY
// SHARE, so a purge of the target waits for the write and a write waits for the purge.

func (s *Store) set(ctx context.Context, tx pgx.Tx, in entitylabel.SetInput) (entitylabel.Label, error) {
	_, ok, err := db.Optional(s.q.LockEntityNode(ctx, tx, sqlgen.LockEntityNodeParams{EntityType: string(in.Target.Type), EntityID: in.Target.UUID}))
	if err != nil {
		return entitylabel.Label{}, db.TranslateError(err, fieldType(), errcode.Update)
	}
	if !ok {
		return entitylabel.Label{}, errcode.NewEntity(fieldType(), errcode.Update, errcode.NotFound)
	}
	r, err := s.q.SetEntityLabel(ctx, tx, sqlgen.SetEntityLabelParams{
		EntityType: string(in.Target.Type), EntityID: in.Target.UUID, Key: in.Key, Value: in.Value,
	})
	if err != nil {
		return entitylabel.Label{}, db.TranslateError(err, fieldType(), errcode.Update)
	}
	return toLabel(r), nil
}

// PartialBulkSet sets each label of items. The labels of one target succeed or fail together,
// and a target that fails does not undo the others. The gate is the UPDATE of each target.
func (s *Store) PartialBulkSet(ctx context.Context, items []entitylabel.SetInput) (entitylabel.BulkSetResult, error) {
	if err := entitylabel.ValidateBulkSet(items); err != nil {
		return entitylabel.BulkSetResult{}, err
	}
	w := bulkSetWrite{s: s, byTarget: map[entity.RuntimeID][]entitylabel.SetInput{}}
	for _, it := range items {
		if _, ok := w.byTarget[it.Target]; !ok {
			w.targets = append(w.targets, it.Target)
		}
		w.byTarget[it.Target] = append(w.byTarget[it.Target], it)
	}
	res, err := pipeline.WriteBulk(ctx, s.env, w)
	if err != nil {
		return entitylabel.BulkSetResult{}, err
	}
	var out entitylabel.BulkSetResult
	for _, ls := range res.Successes {
		out.Labels = append(out.Labels, ls...)
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, entitylabel.BulkSetFailure{Target: f.ID, Err: f.Err})
	}
	return out, nil
}

// bulkSetWrite is the bulk write of PartialBulkSet. An item is a target, and its body writes
// every label of that target.
type bulkSetWrite struct {
	s        *Store
	targets  []entity.RuntimeID
	byTarget map[entity.RuntimeID][]entitylabel.SetInput
}

func (bulkSetWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: entitylabel.BulkSetOperation(), Kind: rbac.BulkEntities}
}

func (w bulkSetWrite) Items() []entity.RuntimeID { return w.targets }

func (bulkSetWrite) Targets(t entity.RuntimeID) []entity.RuntimeID { return []entity.RuntimeID{t} }

func (w bulkSetWrite) Write(ctx context.Context, tx pgx.Tx, t entity.RuntimeID) ([]entitylabel.Label, error) {
	labels := make([]entitylabel.Label, 0, len(w.byTarget[t]))
	for _, in := range w.byTarget[t] {
		l, err := w.s.set(ctx, tx, in)
		if err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}
	return labels, nil
}

// owners reads the owner of each label of ids from the primary, before the gate decides. A
// label that does not exist has no entry.
func (s *Store) owners(ctx context.Context, ids []entity.EntityLabelID) (map[entity.EntityLabelID]entity.RuntimeID, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := s.q.ListEntityLabelOwners(ctx, s.env.Pools.Primary(), raw)
	if err != nil {
		return nil, db.TranslateError(err, fieldType(), errcode.Read)
	}
	out := make(map[entity.EntityLabelID]entity.RuntimeID, len(rows))
	for _, r := range rows {
		out[labelID(r.ID)] = entity.RuntimeID{Type: entity.Type(r.EntityType), UUID: r.EntityID}
	}
	return out, nil
}

// Get returns a label. The gate is the READ of its owner, so a label of an owner the acting
// user cannot read is as if it did not exist. It reads from the primary and records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.EntityLabelID) (entitylabel.Label, error) {
	owner, err := s.ownerOf(ctx, id, errcode.Read)
	if err != nil {
		return entitylabel.Label{}, err
	}
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id, owner: owner})
}

// ownerOf is the owner of the label id, or Forbidden: a label that does not exist and one the
// acting user cannot reach answer the same.
func (s *Store) ownerOf(ctx context.Context, id entity.EntityLabelID, op errcode.Operation) (entity.RuntimeID, error) {
	owners, err := s.owners(ctx, []entity.EntityLabelID{id})
	if err != nil {
		return entity.RuntimeID{}, err
	}
	o, ok := owners[id]
	if !ok {
		return entity.RuntimeID{}, errcode.NewEntity(fieldType(), op, errcode.Forbidden)
	}
	return o, nil
}

// getRead is the read of Get.
type getRead struct {
	s     *Store
	id    entity.EntityLabelID
	owner entity.RuntimeID
}

func (r getRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: entitylabel.GetOperation(), ID: r.owner}
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (entitylabel.Label, error) {
	row, err := r.s.q.GetEntityLabel(ctx, tx, r.id.UUID())
	if err != nil {
		return entitylabel.Label{}, db.TranslateError(err, fieldType(), errcode.Read)
	}
	return toLabel(row), nil
}

// BulkGet reads each label of ids. One whose owner the acting user cannot read, or that does
// not exist, is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.EntityLabelID) (query.Partial[entity.EntityLabelID, entitylabel.Label], error) {
	if err := entitylabel.ValidateBulkIDs(ids); err != nil {
		return query.Partial[entity.EntityLabelID, entitylabel.Label]{}, err
	}
	owners, err := s.owners(ctx, ids)
	if err != nil {
		return query.Partial[entity.EntityLabelID, entitylabel.Label]{}, err
	}
	known, missing := splitKnown(ids, owners, errcode.Read)
	if len(known) == 0 {
		return query.Partial[entity.EntityLabelID, entitylabel.Label]{Failed: missing}, nil
	}
	res, err := pipeline.ReadBulk(ctx, s.env, bulkGetRead{s: s, ids: known, owners: owners})
	if err != nil {
		return res, err
	}
	res.Failed = append(res.Failed, missing...)
	return res, nil
}

// splitKnown splits ids into those that have an owner and a Forbidden failure for each that has none.
func splitKnown(ids []entity.EntityLabelID, owners map[entity.EntityLabelID]entity.RuntimeID, op errcode.Operation) ([]entity.EntityLabelID, []query.Failure[entity.EntityLabelID]) {
	var known []entity.EntityLabelID
	var missing []query.Failure[entity.EntityLabelID]
	for _, id := range ids {
		if _, ok := owners[id]; ok {
			known = append(known, id)
			continue
		}
		missing = append(missing, query.Failure[entity.EntityLabelID]{ID: id, Err: errcode.NewEntity(fieldType(), op, errcode.Forbidden)})
	}
	return known, missing
}

// bulkGetRead is the bulk read of BulkGet.
type bulkGetRead struct {
	s      *Store
	ids    []entity.EntityLabelID
	owners map[entity.EntityLabelID]entity.RuntimeID
}

func (bulkGetRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: entitylabel.BulkGetOperation(), Kind: rbac.BulkEntities}
}

func (bulkGetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetRead) Items() []entity.EntityLabelID { return r.ids }

func (r bulkGetRead) Targets(id entity.EntityLabelID) []entity.RuntimeID {
	return []entity.RuntimeID{r.owners[id]}
}

func (r bulkGetRead) Read(ctx context.Context, tx pgx.Tx, id entity.EntityLabelID) (entitylabel.Label, error) {
	row, err := r.s.q.GetEntityLabel(ctx, tx, id.UUID())
	if err != nil {
		return entitylabel.Label{}, db.TranslateError(err, fieldType(), errcode.Read)
	}
	return toLabel(row), nil
}

// Purge deletes a label and returns it as it was. The gate is the UPDATE of its owner.
func (s *Store) Purge(ctx context.Context, id entity.EntityLabelID) (entitylabel.Label, error) {
	owner, err := s.ownerOf(ctx, id, errcode.Purge)
	if err != nil {
		return entitylabel.Label{}, err
	}
	return pipeline.Write(ctx, s.env, purgeWrite{s: s, id: id, owner: owner})
}

// purgeWrite is the write of Purge.
type purgeWrite struct {
	s     *Store
	id    entity.EntityLabelID
	owner entity.RuntimeID
}

func (w purgeWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: entitylabel.PurgeOperation(), ID: w.owner}
}

// AuditDetail names the label. A bulk purge has no detail: its entries name the owners.
func (w purgeWrite) AuditDetail() string { return "label " + w.id.String() }

func (w purgeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (entitylabel.Label, error) {
	return w.s.purge(ctx, tx, w.id)
}

// purge deletes the label and returns it as it was, or NotFound.
func (s *Store) purge(ctx context.Context, tx pgx.Tx, id entity.EntityLabelID) (entitylabel.Label, error) {
	cur, err := s.q.GetEntityLabel(ctx, tx, id.UUID())
	if err != nil {
		return entitylabel.Label{}, db.TranslateError(err, fieldType(), errcode.Purge)
	}
	n, err := s.q.DeleteEntityLabel(ctx, tx, id.UUID())
	if err != nil {
		return entitylabel.Label{}, db.TranslateError(err, fieldType(), errcode.Purge)
	}
	if n == 0 {
		return entitylabel.Label{}, errcode.NewEntity(fieldType(), errcode.Purge, errcode.NotFound)
	}
	return toLabel(cur), nil
}

// PartialBulkPurge deletes each label of ids. A label that fails is in Failed and does not undo
// the others. The gate is the UPDATE of the owner of each label.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.EntityLabelID) (query.Partial[entity.EntityLabelID, entitylabel.Label], error) {
	if err := entitylabel.ValidateBulkIDs(ids); err != nil {
		return query.Partial[entity.EntityLabelID, entitylabel.Label]{}, err
	}
	owners, err := s.owners(ctx, ids)
	if err != nil {
		return query.Partial[entity.EntityLabelID, entitylabel.Label]{}, err
	}
	known, missing := splitKnown(ids, owners, errcode.Purge)
	res, err := pipeline.WriteBulk(ctx, s.env, bulkPurgeWrite{s: s, ids: known, owners: owners})
	if err != nil {
		return res, err
	}
	res.Failed = append(res.Failed, missing...)
	return res, nil
}

// bulkPurgeWrite is the bulk write of PartialBulkPurge.
type bulkPurgeWrite struct {
	s      *Store
	ids    []entity.EntityLabelID
	owners map[entity.EntityLabelID]entity.RuntimeID
}

func (bulkPurgeWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: entitylabel.BulkPurgeOperation(), Kind: rbac.BulkEntities}
}

func (w bulkPurgeWrite) Items() []entity.EntityLabelID { return w.ids }

func (w bulkPurgeWrite) Targets(id entity.EntityLabelID) []entity.RuntimeID {
	return []entity.RuntimeID{w.owners[id]}
}

func (w bulkPurgeWrite) Write(ctx context.Context, tx pgx.Tx, id entity.EntityLabelID) (entitylabel.Label, error) {
	return w.s.purge(ctx, tx, id)
}
