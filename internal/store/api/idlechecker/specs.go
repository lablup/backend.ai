package idlecheckerstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/idlechecker/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toIdleChecker(r sqlgen.GetIdleCheckerRow) (idlechecker.IdleChecker, error) {
	settings, err := entityext.NewSettings(r.Settings)
	if err != nil {
		return idlechecker.IdleChecker{}, errcode.NewEntity(idlechecker.Type(), errcode.Read, errcode.Internal).Wrap(err)
	}
	v := idlechecker.IdleChecker{
		ID:                        r.ID,
		Name:                      r.Name,
		Type:                      r.Type,
		Settings:                  settings,
		MetricPresetID:            r.MetricPresetID,
		TargetSessionTypes:        r.TargetSessionTypes,
		InitialGracePeriodSeconds: r.InitialGracePeriodSeconds,
		CreatedAt:                 r.CreatedAt.Time,
		UpdatedAt:                 r.UpdatedAt.Time,
	}
	if v.TargetSessionTypes == nil {
		v.TargetSessionTypes = []string{}
	}
	if r.Description.Valid {
		v.Description = &r.Description.String
	}
	return v, nil
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func presetUUID(id *entity.MetricPresetID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: id.UUID(), Valid: true}
}

// checkSettings checks the settings against the entity extension of the type and, for a
// utilization checker, the labels against the metric preset. It returns the settings.
func (s *Store) checkSettings(ctx context.Context, tx pgx.Tx, c kindCheck) (entityext.Settings, error) {
	op := c.op
	name, err := entityext.ParseName(c.typ)
	if err != nil {
		return entityext.Settings{}, idlechecker.InvalidInput(op, c.typ+" is not a type of an idle checker")
	}
	settings, err := s.registry.Validate(op, name, c.raw, nil)
	if err != nil {
		return entityext.Settings{}, err
	}
	if err := idlechecker.CheckPresetFor(op, c.typ, c.preset != nil); err != nil {
		return entityext.Settings{}, err
	}
	if c.preset != nil {
		if err := s.checkPreset(ctx, tx, presetCheck{op: op, settings: settings, preset: *c.preset}); err != nil {
			return entityext.Settings{}, err
		}
	}
	return settings, nil
}

// kindCheck is the type, the settings and the metric preset a write leaves the row with, and
// the operation an error names.
type kindCheck struct {
	op     errcode.Operation
	typ    string
	raw    []byte
	preset *entity.MetricPresetID
}

// presetCheck is the settings of a utilization checker and the preset they are checked against.
type presetCheck struct {
	op       errcode.Operation
	settings entityext.Settings
	preset   entity.MetricPresetID
}

// checkPreset refuses a preset that does not exist or is of the target type agent, and the
// labels of the settings the preset does not declare.
func (s *Store) checkPreset(ctx context.Context, tx pgx.Tx, c presetCheck) error {
	op := c.op
	p, found, err := db.Optional(s.q.GetPresetLabels(ctx, tx, c.preset))
	if err != nil {
		return db.TranslateError(err, idlechecker.Type(), op)
	}
	if !found {
		return idlechecker.InvalidInput(op, "the metric preset does not exist")
	}
	if p.TargetType.Valid && p.TargetType.String == "agent" {
		return idlechecker.InvalidInput(op, "an idle checker takes a session metric preset, not an agent one")
	}
	return idlechecker.CheckUtilizationLabels(op, c.settings, p.FilterLabels, p.GroupLabels)
}

// createSpec is the row.EntityCreator of an idle checker: the row and the node created in
// the global scope.
type createSpec struct {
	s        *Store
	in       idlechecker.CreateInput
	settings entityext.Settings
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (idlechecker.IdleChecker, error) {
	p := sqlgen.CreateIdleCheckerParams{
		Name:                      c.in.Name,
		Description:               text(c.in.Description),
		Type:                      c.in.Type,
		Settings:                  c.settings.JSON(),
		MetricPresetID:            c.in.MetricPresetID,
		TargetSessionTypes:        c.in.TargetSessionTypes,
		InitialGracePeriodSeconds: int32(c.in.InitialGracePeriodSeconds),
	}
	created, err := c.s.q.CreateIdleChecker(ctx, tx, p)
	if err != nil {
		return idlechecker.IdleChecker{}, db.TranslateError(err, idlechecker.Type(), errcode.Create)
	}
	return toIdleChecker(sqlgen.GetIdleCheckerRow(created))
}

func (createSpec) Target(v idlechecker.IdleChecker) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(idlechecker.IdleChecker) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. It checks the type, the settings
// and the preset the row ends up with.
type updateSpec struct {
	s  *Store
	id entity.IdleCheckerID
	in idlechecker.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[idlechecker.IdleChecker], error) {
	in, q := u.in, u.s.q
	none := row.Updated[idlechecker.IdleChecker]{}
	cur, found, err := db.Optional(q.LockIdleChecker(ctx, tx, u.id))
	if err != nil {
		return none, db.TranslateError(err, idlechecker.Type(), errcode.Update)
	}
	if !found {
		return none, nil
	}
	p := sqlgen.UpdateIdleCheckerParams{ID: u.id}
	if v, ok := in.Name.Get(); ok {
		p.Name = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := in.Description.Get(); ok {
		p.Description = pgtype.Text{String: v, Valid: true}
	}
	p.ClearDescription = in.Description.IsNull()
	if v, ok := in.TargetSessionTypes.Get(); ok {
		p.TargetSessionTypes = v
	}
	if v, ok := in.InitialGracePeriodSeconds.Get(); ok {
		p.InitialGracePeriodSeconds = pgtype.Int4{Int32: int32(v), Valid: true}
	}
	if err := u.applyKind(ctx, tx, cur, &p); err != nil {
		return none, err
	}
	r, found, err := db.Optional(q.UpdateIdleChecker(ctx, tx, p))
	if err != nil {
		return none, db.TranslateError(err, idlechecker.Type(), errcode.Update)
	}
	if !found {
		return none, nil
	}
	v, err := toIdleChecker(sqlgen.GetIdleCheckerRow(r))
	if err != nil {
		return none, err
	}
	return row.Updated[idlechecker.IdleChecker]{Value: v, Change: row.Changed}, nil
}

// applyKind sets the type, the settings and the preset of p and checks what the row ends up
// with. A change of none of them is not checked.
func (u updateSpec) applyKind(ctx context.Context, tx pgx.Tx, cur sqlgen.LockIdleCheckerRow, p *sqlgen.UpdateIdleCheckerParams) error {
	in := u.in
	if in.Type.IsOmitted() && in.Settings.IsOmitted() && in.MetricPresetID.IsOmitted() {
		return nil
	}
	typ, preset, raw := cur.Type, cur.MetricPresetID, cur.Settings
	if v, ok := in.Type.Get(); ok {
		if err := u.checkTypeChange(cur.Type, v); err != nil {
			return err
		}
		typ = v
		p.Type = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := in.Settings.Get(); ok {
		raw = v
	}
	switch {
	case in.MetricPresetID.IsNull():
		preset = nil
		p.ClearMetricPreset = true
	case in.MetricPresetID.IsSet():
		v, _ := in.MetricPresetID.Get()
		preset = &v
		p.MetricPresetID = presetUUID(&v)
	}
	settings, err := u.s.checkSettings(ctx, tx, kindCheck{op: errcode.Update, typ: typ, raw: raw, preset: preset})
	if err != nil {
		return err
	}
	p.Settings = settings.JSON()
	return nil
}

// checkTypeChange refuses a type that is not enabled, unless the row has it already.
func (u updateSpec) checkTypeChange(from, to string) error {
	fromName, err := entityext.ParseName(from)
	if err != nil {
		return errcode.NewEntity(idlechecker.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	toName, err := entityext.ParseName(to)
	if err != nil {
		return idlechecker.InvalidInput(errcode.Update, to+" is not a type of an idle checker")
	}
	return u.s.registry.CheckChange(&fromName, toName, false)
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of an idle checker. The foreign keys delete its bindings and
// the checks of its sessions; the metric preset is not touched.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.IdleCheckerID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeIdleChecker(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, idlechecker.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
