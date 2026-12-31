package deploymentrevisionpresetstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deploymentrevisionpreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toPreset(r sqlgen.GetDeploymentRevisionPresetRow) deploymentrevisionpreset.Preset {
	v := deploymentrevisionpreset.Preset{
		ID:               r.ID,
		RuntimeVariantID: r.RuntimeVariantID,
		Name:             r.Name,
		Description:      textPtr(r.Description),
		Rank:             r.Rank,
		ImageID:          r.ImageID,
		ClusterMode:      deploymentrevisionpreset.ClusterMode(r.ClusterMode),
		ClusterSize:      r.ClusterSize,
		ResourceOpts:     r.ResourceOpts,
		StartupCommand:   textPtr(r.StartupCommand),
		BootstrapScript:  textPtr(r.BootstrapScript),
		Environ:          r.Environ,
		ModelDefinition:  r.ModelDefinition,
		Defaults: deploymentrevisionpreset.Defaults{
			ReplicaCount:     r.ReplicaCount,
			Strategy:         r.Strategy,
			StrategySettings: r.StrategySettings,
		},
		CreatedAt: r.CreatedAt.Time,
		UpdatedAt: r.UpdatedAt.Time,
	}
	if r.IngressFrontendsSpecified {
		v.Defaults.IngressFrontends = []deploymentrevisionpreset.IngressFrontend{}
	}
	if r.RevisionHistoryLimit.Valid {
		n := r.RevisionHistoryLimit.Int32
		v.Defaults.RevisionHistoryLimit = &n
	}
	return v
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func int4(n *int32) pgtype.Int4 {
	if n == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *n, Valid: true}
}

func bytesOrNil(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

// withChildren reads the slots, the values and the ingress frontends of one preset.
func (s *Store) withChildren(ctx context.Context, tx pgx.Tx, p deploymentrevisionpreset.Preset) (deploymentrevisionpreset.Preset, error) {
	items := []deploymentrevisionpreset.Preset{p}
	if err := s.fill(ctx, tx, items); err != nil {
		return deploymentrevisionpreset.Preset{}, err
	}
	return items[0], nil
}

// fill reads the slots, the values and the ingress frontends of the presets in three queries
// and sets them in place.
func (s *Store) fill(ctx context.Context, tx pgx.Tx, items []deploymentrevisionpreset.Preset) error {
	ids := make([]uuid.UUID, len(items))
	at := make(map[entity.DeploymentPresetID]int, len(items))
	for i, p := range items {
		ids[i] = p.ID.UUID()
		at[p.ID] = i
		items[i].Slots, items[i].Values = nil, nil
		// A list that is specified stays a list, not nil, when it has no item.
		if items[i].Defaults.IngressFrontends != nil {
			items[i].Defaults.IngressFrontends = []deploymentrevisionpreset.IngressFrontend{}
		}
	}
	slots, err := s.q.ListDeploymentRevisionPresetSlots(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, deploymentrevisionpreset.Type(), errcode.Read)
	}
	for _, r := range slots {
		i := at[r.PresetID]
		items[i].Slots = append(items[i].Slots, deploymentrevisionpreset.Slot{Name: r.SlotName, Quantity: r.Quantity})
	}
	values, err := s.q.ListDeploymentRevisionPresetValues(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, deploymentrevisionpreset.Type(), errcode.Read)
	}
	for _, r := range values {
		i := at[r.PresetID]
		items[i].Values = append(items[i].Values, deploymentrevisionpreset.Value{RuntimeVariantPresetID: r.RuntimeVariantPresetID, Value: r.Value})
	}
	frontends, err := s.q.ListDeploymentRevisionPresetIngressFrontends(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, deploymentrevisionpreset.Type(), errcode.Read)
	}
	for _, r := range frontends {
		i := at[r.PresetID]
		f := deploymentrevisionpreset.IngressFrontend{GroupID: r.IngressGatewayGroupID}
		if r.TargetPort.Valid {
			f.TargetPort = &r.TargetPort.Int32
		}
		items[i].Defaults.IngressFrontends = append(items[i].Defaults.IngressFrontends, f)
	}
	return nil
}

// children is the slots, the values and the ingress frontends of one preset a write sets. A
// nil list stays when it replaces the children of an update.
type children struct {
	id      entity.DeploymentPresetID
	variant entity.RuntimeVariantID
	op      errcode.Operation
	slots   []deploymentrevisionpreset.Slot
	values  []deploymentrevisionpreset.Value
	// frontends replaces the list when replaceFrontends, a nil one leaving no item.
	frontends        []deploymentrevisionpreset.IngressFrontend
	replaceFrontends bool
}

// replace replaces the slots, then the values, then the ingress frontends, where they are given.
func (s *Store) replaceChildren(ctx context.Context, tx pgx.Tx, w children) error {
	wrap := func(err error) error { return db.TranslateError(err, deploymentrevisionpreset.Type(), w.op) }
	if w.slots != nil {
		if err := s.q.DeleteDeploymentRevisionPresetSlots(ctx, tx, w.id); err != nil {
			return wrap(err)
		}
		if err := s.insertSlots(ctx, tx, w); err != nil {
			return err
		}
	}
	if w.values != nil {
		if err := s.q.DeleteDeploymentRevisionPresetValues(ctx, tx, w.id); err != nil {
			return wrap(err)
		}
		if err := s.insertValues(ctx, tx, w); err != nil {
			return err
		}
	}
	if w.replaceFrontends {
		if err := s.q.DeleteDeploymentRevisionPresetIngressFrontends(ctx, tx, w.id); err != nil {
			return wrap(err)
		}
		if err := s.insertIngressFrontends(ctx, tx, w); err != nil {
			return err
		}
	}
	return nil
}

// insertIngressFrontends writes the ingress frontends of a preset, each in its own statement so
// that the foreign key of a group that does not exist names its item. Whether a domain and a
// project may use a group is checked when a deployment is created.
func (s *Store) insertIngressFrontends(ctx context.Context, tx pgx.Tx, w children) error {
	const groupKey = "fk_deployment_revision_preset_ingress_frontends_group_id"
	for i, f := range w.frontends {
		p := sqlgen.CreateDeploymentRevisionPresetIngressFrontendParams{
			PresetID: w.id, Position: int32(i + 1), IngressGatewayGroupID: f.GroupID}
		if f.TargetPort != nil {
			p.TargetPort = pgtype.Int4{Int32: *f.TargetPort, Valid: true}
		}
		err := s.q.CreateDeploymentRevisionPresetIngressFrontend(ctx, tx, p)
		if db.ForeignKeyViolated(err, groupKey) {
			const msg = "the ingress gateway group does not exist"
			path := fmt.Sprintf("deployment_defaults.ingress_frontends[%d]", i)
			return errors.Join(db.TranslateErrorMsg(err, deploymentrevisionpreset.Type(), w.op, map[string]string{groupKey: msg}),
				entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: msg}})
		}
		if err != nil {
			return db.TranslateError(err, deploymentrevisionpreset.Type(), w.op)
		}
	}
	return nil
}

func (s *Store) insertSlots(ctx context.Context, tx pgx.Tx, w children) error {
	id, op, slots := w.id, w.op, w.slots
	if len(slots) == 0 {
		return nil
	}
	names := make([]string, len(slots))
	for i, sl := range slots {
		names[i] = sl.Name
	}
	types, err := s.q.ListResourceSlotTypes(ctx, tx, names)
	if err != nil {
		return db.TranslateError(err, deploymentrevisionpreset.Type(), op)
	}
	byName := make(map[string]uuid.UUID, len(types))
	for _, t := range types {
		byName[t.SlotName] = t.ID.UUID()
	}
	typeIDs := make([]uuid.UUID, len(slots))
	quantities := make([]pgtype.Numeric, len(slots))
	for i, sl := range slots {
		tid, ok := byName[sl.Name]
		if !ok {
			return errcode.NewEntity(deploymentrevisionpreset.Type(), op, errcode.InvalidInput).WithMsg(fmt.Sprintf("%q is not a resource slot", sl.Name))
		}
		typeIDs[i] = tid
		if err := quantities[i].Scan(sl.Quantity); err != nil {
			return errcode.NewEntity(deploymentrevisionpreset.Type(), op, errcode.InvalidInput).WithMsg("the quantity of " + sl.Name + " is not a decimal")
		}
	}
	if err := s.q.CreateDeploymentRevisionPresetSlots(ctx, tx, sqlgen.CreateDeploymentRevisionPresetSlotsParams{PresetID: id, SlotTypeIds: typeIDs, Quantities: quantities}); err != nil {
		return db.TranslateError(err, deploymentrevisionpreset.Type(), op)
	}
	return nil
}

// insertValues checks each value against the value type of its runtime variant preset, which
// must belong to the runtime variant of the preset, then writes them.
func (s *Store) insertValues(ctx context.Context, tx pgx.Tx, w children) error {
	id, variant, op, values := w.id, w.variant, w.op, w.values
	if len(values) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(values))
	texts := make([]string, len(values))
	for i, v := range values {
		ids[i] = v.RuntimeVariantPresetID.UUID()
		texts[i] = v.Value
	}
	found, err := s.q.ListRuntimeVariantPresetTypes(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, deploymentrevisionpreset.Type(), op)
	}
	types := make(map[entity.RuntimeVariantPresetID]sqlgen.ListRuntimeVariantPresetTypesRow, len(found))
	for _, f := range found {
		types[f.ID] = f
	}
	for _, v := range values {
		t, ok := types[v.RuntimeVariantPresetID]
		if !ok || t.RuntimeVariantID != variant {
			return errcode.NewEntity(deploymentrevisionpreset.Type(), op, errcode.InvalidInput).
				WithMsg(fmt.Sprintf("runtime variant preset %s is not a preset of the runtime variant", v.RuntimeVariantPresetID))
		}
		if err := deploymentrevisionpreset.CheckValue(op, v.RuntimeVariantPresetID, t.ValueType, v.Value); err != nil {
			return err
		}
	}
	if err := s.q.CreateDeploymentRevisionPresetValues(ctx, tx, sqlgen.CreateDeploymentRevisionPresetValuesParams{PresetID: id, VariantPresetIds: ids, Values: texts}); err != nil {
		return db.TranslateError(err, deploymentrevisionpreset.Type(), op)
	}
	return nil
}

// createSpec is the row.EntityCreator of a preset: the row, its slots and values, and the node
// created in the public scope.
type createSpec struct {
	s      *Store
	in     deploymentrevisionpreset.CreateInput
	public entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (deploymentrevisionpreset.Preset, error) {
	op := errcode.Create
	strategy, settings := c.in.EffectiveStrategy()
	if err := checkStrategy(op, strategy, settings); err != nil {
		return deploymentrevisionpreset.Preset{}, err
	}
	d := c.in.Defaults
	p := sqlgen.CreateDeploymentRevisionPresetParams{
		RuntimeVariantID: c.in.RuntimeVariantID, Name: c.in.Name, Description: text(c.in.Description),
		RankStep: deploymentrevisionpreset.RankStep, ImageID: c.in.ImageID,
		ModelDefinition: bytesOrNil(c.in.ModelDefinition), ResourceOpts: bytesOrNil(c.in.ResourceOpts),
		ClusterSize: int4(c.in.ClusterSize), StartupCommand: text(c.in.StartupCommand), BootstrapScript: text(c.in.BootstrapScript),
		Environ: bytesOrNil(c.in.Environ), ReplicaCount: int4(d.ReplicaCount), RevisionHistoryLimit: int4(d.RevisionHistoryLimit),
		Strategy: strategy, StrategySettings: settings,
	}
	if c.in.ClusterMode != nil {
		p.ClusterMode = pgtype.Text{String: string(*c.in.ClusterMode), Valid: true}
	}
	p.IngressFrontendsSpecified = d.IngressFrontends != nil
	created, err := c.s.q.CreateDeploymentRevisionPreset(ctx, tx, p)
	if err != nil {
		return deploymentrevisionpreset.Preset{}, db.TranslateError(err, deploymentrevisionpreset.Type(), op)
	}
	out := toPreset(sqlgen.GetDeploymentRevisionPresetRow(created))
	w := children{id: out.ID, variant: out.RuntimeVariantID, op: op, slots: c.in.Slots, values: c.in.Values, frontends: d.IngressFrontends}
	if err := c.s.insertSlots(ctx, tx, w); err != nil {
		return deploymentrevisionpreset.Preset{}, err
	}
	if err := c.s.insertValues(ctx, tx, w); err != nil {
		return deploymentrevisionpreset.Preset{}, err
	}
	if err := c.s.insertIngressFrontends(ctx, tx, w); err != nil {
		return deploymentrevisionpreset.Preset{}, err
	}
	return c.s.withChildren(ctx, tx, out)
}

func (createSpec) Target(v deploymentrevisionpreset.Preset) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(deploymentrevisionpreset.Preset) []entity.RuntimeID {
	return []entity.RuntimeID{c.public}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	s  *Store
	id entity.DeploymentPresetID
	in deploymentrevisionpreset.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[deploymentrevisionpreset.Preset], error) {
	op := errcode.Update
	wrap := func(err error) error { return db.TranslateError(err, deploymentrevisionpreset.Type(), op) }
	cur, found, err := db.Optional(u.s.q.LockDeploymentRevisionPreset(ctx, tx, u.id))
	if err != nil {
		return row.Updated[deploymentrevisionpreset.Preset]{}, wrap(err)
	}
	if !found {
		return row.Updated[deploymentrevisionpreset.Preset]{}, nil
	}
	if u.in.ChangesStrategy() {
		strategy, settings := u.in.EffectiveStrategy(cur.Strategy, cur.StrategySettings)
		if err := checkStrategy(op, strategy, settings); err != nil {
			return row.Updated[deploymentrevisionpreset.Preset]{}, err
		}
	}
	r, found, err := db.Optional(u.s.q.UpdateDeploymentRevisionPreset(ctx, tx, u.params()))
	if err != nil {
		return row.Updated[deploymentrevisionpreset.Preset]{}, wrap(err)
	}
	if !found {
		return row.Updated[deploymentrevisionpreset.Preset]{}, nil
	}
	frontends, _ := u.in.Defaults.IngressFrontends.Get()
	if err := u.s.replaceChildren(ctx, tx, children{id: u.id, variant: cur.RuntimeVariantID, op: op, slots: u.in.Slots, values: u.in.Values,
		frontends: frontends, replaceFrontends: !u.in.Defaults.IngressFrontends.IsOmitted()}); err != nil {
		return row.Updated[deploymentrevisionpreset.Preset]{}, err
	}
	out, err := u.s.withChildren(ctx, tx, toPreset(sqlgen.GetDeploymentRevisionPresetRow(r)))
	if err != nil {
		return row.Updated[deploymentrevisionpreset.Preset]{}, err
	}
	return row.Updated[deploymentrevisionpreset.Preset]{Value: out, Change: row.Changed}, nil
}

func (u updateSpec) params() sqlgen.UpdateDeploymentRevisionPresetParams {
	in := u.in
	p := sqlgen.UpdateDeploymentRevisionPresetParams{
		ID: u.id, ResourceOpts: bytesOrNil(in.ResourceOpts), Environ: bytesOrNil(in.Environ),
		ClearDescription: in.Description.IsNull(), ClearStartupCommand: in.StartupCommand.IsNull(),
		ClearBootstrapScript: in.BootstrapScript.IsNull(), ClearModelDefinition: in.ModelDefinition.IsNull(),
		ClearRevisionHistoryLimit: in.Defaults.RevisionHistoryLimit.IsNull(),
		StrategySettings:          bytesOrNil(in.Defaults.StrategySettings),
	}
	p.Name = text(in.Name)
	p.Description = textSet(in.Description)
	p.StartupCommand = textSet(in.StartupCommand)
	p.BootstrapScript = textSet(in.BootstrapScript)
	p.Rank = int4(in.Rank)
	p.ClusterSize = int4(in.ClusterSize)
	p.ReplicaCount = int4(in.Defaults.ReplicaCount)
	if in.ImageID != nil {
		p.ImageID = uuid.NullUUID{UUID: in.ImageID.UUID(), Valid: true}
	}
	if in.ClusterMode != nil {
		p.ClusterMode = pgtype.Text{String: string(*in.ClusterMode), Valid: true}
	}
	if raw, ok := in.ModelDefinition.Get(); ok {
		p.ModelDefinition = raw
	}
	if !in.Defaults.IngressFrontends.IsOmitted() {
		p.IngressFrontendsSpecified = pgtype.Bool{Bool: !in.Defaults.IngressFrontends.IsNull(), Valid: true}
	}
	if n, ok := in.Defaults.RevisionHistoryLimit.Get(); ok {
		p.RevisionHistoryLimit = pgtype.Int4{Int32: n, Valid: true}
	}
	p.Strategy = text(in.Defaults.Strategy)
	return p
}

func textSet(v patch.Value[string]) pgtype.Text {
	s, ok := v.Get()
	return pgtype.Text{String: s, Valid: ok}
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a preset. The slots, the values and the ingress frontends go with the row. Nothing
// refuses a purge: the revisions made from the preset keep their values.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.DeploymentPresetID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteDeploymentRevisionPreset(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, deploymentrevisionpreset.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }

// checkStrategy checks a strategy and its settings with deployment.CheckStrategy and answers
// the error of a preset.
func checkStrategy(op errcode.Operation, strategy string, settings []byte) error {
	err := deployment.CheckStrategy(op, strategy, settings)
	if e, ok := err.(*errcode.Error); ok {
		return errcode.NewEntity(deploymentrevisionpreset.Type(), op, e.Kind).WithMsg(e.Msg)
	}
	return err
}
