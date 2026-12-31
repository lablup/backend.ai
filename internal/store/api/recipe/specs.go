package recipestore

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// content is the revision of a create as it is stored: the settings and inputs without their
// references, and the references apart.
type content struct {
	common []byte
	inputs []byte
	// configurations holds the settings of each configuration, in the order of the input.
	configurations [][]byte
	references     []reference
}

// reference is a row of recipe_references. configuration is the index of the configuration
// that names it, or -1 for the common settings and the inputs.
type reference struct {
	configuration int
	recipe.PlacedReference
}

// split takes the references out of a checked input. op is the write it is for.
func split(op errcode.Operation, in recipe.CreateInput) (content, error) {
	var out content
	stored := func(configuration int, s recipe.Settings) ([]byte, error) {
		bare, refs := recipe.Split(s)
		for _, r := range refs {
			out.references = append(out.references, reference{configuration: configuration, PlacedReference: r})
		}
		return recipe.Marshal(bare)
	}
	var err error
	if out.common, err = stored(-1, in.Common); err != nil {
		return content{}, err
	}
	for i, c := range in.Configurations {
		raw, err := stored(i, c.Settings)
		if err != nil {
			return content{}, err
		}
		out.configurations = append(out.configurations, raw)
	}
	inputs, refs := recipe.SplitInputs(in.Inputs)
	for _, r := range refs {
		out.references = append(out.references, reference{configuration: -1, PlacedReference: r})
	}
	if inputs == nil {
		inputs = []recipe.Input{}
	}
	if out.inputs, err = json.Marshal(inputs, json.Deterministic(true)); err != nil {
		return content{}, fmt.Errorf("write recipe inputs: %w", err)
	}
	for _, r := range out.references {
		if _, ok := r.Reference.ID(); !ok {
			return content{}, invalid(op, "a deleted reference cannot be saved: "+r.Path)
		}
	}
	return out, nil
}

// readEnds are the images and virtual folders the revision names, each once.
func (c content) readEnds() []entity.RuntimeID {
	var out []entity.RuntimeID
	for _, r := range c.references {
		id, _ := r.Reference.ID()
		var end entity.RuntimeID
		switch r.Kind {
		case recipe.ReferenceImage:
			end = entity.NewID[entity.ImageKind](id).Runtime()
		case recipe.ReferenceVFolder:
			end = entity.NewID[entity.VFolderKind](id).Runtime()
		case recipe.ReferenceRuntimeVariant, recipe.ReferenceRuntimeVariantPreset, recipe.ReferenceIngressGatewayGroup:
			continue
		}
		if !slices.Contains(out, end) {
			out = append(out, end)
		}
	}
	return out
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(recipe.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// createSpec is the row.EntityCreator of a recipe, owned and governed by its scope.
type createSpec struct {
	s *Store
	// op is the write the revision is for: the create of the recipe or an update.
	op      errcode.Operation
	in      recipe.CreateInput
	content content
	creator entity.UserID
	// scope is the public scope, the project or the user of the recipe.
	scope entity.RuntimeID
}

// foreignKeys are the messages of the references that only have to exist.
func foreignKeys() map[string]string {
	return map[string]string{
		"fk_recipe_references_image_id_images":                     "an image does not exist",
		"fk_recipe_references_vfolder_id_vfolders":                 "a virtual folder does not exist",
		"fk_recipe_references_runtime_variant_id_runtime_variants": "the runtime variant does not exist",
		"fk_recipe_references_runtime_variant_preset_id":           "a runtime variant preset does not exist",
		"fk_recipe_references_ingress_gateway_group_id":            "an ingress gateway group does not exist",
		"fk_recipe_device_supports_device_model_id_device_models":  "a device model does not exist",
	}
}

func translate(op errcode.Operation, err error) error {
	return db.TranslateErrorMsg(err, recipe.Type(), op, foreignKeys())
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (recipe.Recipe, error) {
	if err := c.lockReferred(ctx, tx, nil); err != nil {
		return recipe.Recipe{}, translate(c.op, err)
	}
	id, err := c.s.q.CreateRecipe(ctx, tx, sqlgen.CreateRecipeParams{
		Name: c.in.Name, Description: textOf(c.in.Description), Kind: string(c.in.Kind), ScopeType: string(c.in.ScopeType),
		ProjectID: c.in.ProjectID, UserID: c.in.UserID, CreatorID: &c.creator,
	})
	if err != nil {
		return recipe.Recipe{}, translate(c.op, err)
	}
	if _, err := c.insertRevision(ctx, tx, id, 1); err != nil {
		return recipe.Recipe{}, translate(c.op, err)
	}
	return c.s.rows.Read(ctx, tx, id, errcode.Create)
}

// lockReferred locks the rows the revision refers to, table by table and in the order of
// their ids. Writing the rows of the revision locks them in the order of the input, which
// deadlocks with a write that locks several of them, such as a merge of device models. A row
// that does not exist is refused with the item that names it. more are further device models
// to lock, which need not exist.
func (c createSpec) lockReferred(ctx context.Context, tx pgx.Tx, more []uuid.UUID) error {
	ids := make(map[recipe.ReferenceKind][]uuid.UUID)
	for _, r := range c.content.references {
		id, _ := r.Reference.ID()
		ids[r.Kind] = append(ids[r.Kind], id)
	}
	models := append(c.deviceModels(), more...)
	q, found := c.s.q, foundRows{references: make(map[recipe.ReferenceKind]map[uuid.UUID]struct{})}
	if v := ids[recipe.ReferenceRuntimeVariant]; len(v) > 0 {
		rows, err := q.LockRecipeRuntimeVariants(ctx, tx, v)
		if err != nil {
			return err
		}
		found.references[recipe.ReferenceRuntimeVariant] = idSet(rows)
	}
	if v := ids[recipe.ReferenceRuntimeVariantPreset]; len(v) > 0 {
		rows, err := q.LockRecipeRuntimeVariantPresets(ctx, tx, v)
		if err != nil {
			return err
		}
		found.references[recipe.ReferenceRuntimeVariantPreset] = idSet(rows)
	}
	if v := ids[recipe.ReferenceImage]; len(v) > 0 {
		rows, err := q.LockRecipeImages(ctx, tx, v)
		if err != nil {
			return err
		}
		found.references[recipe.ReferenceImage] = idSet(rows)
	}
	if v := ids[recipe.ReferenceVFolder]; len(v) > 0 {
		rows, err := q.LockRecipeVFolders(ctx, tx, v)
		if err != nil {
			return err
		}
		found.references[recipe.ReferenceVFolder] = idSet(rows)
	}
	if v := ids[recipe.ReferenceIngressGatewayGroup]; len(v) > 0 {
		rows, err := q.LockRecipeIngressGatewayGroups(ctx, tx, v)
		if err != nil {
			return err
		}
		found.references[recipe.ReferenceIngressGatewayGroup] = idSet(rows)
	}
	if len(models) > 0 {
		rows, err := q.LockRecipeDeviceModels(ctx, tx, models)
		if err != nil {
			return err
		}
		found.models = idSet(rows)
	}
	return c.missing(found)
}

// deviceModels are the device models the revision names.
func (c createSpec) deviceModels() []uuid.UUID {
	var out []uuid.UUID
	for _, g := range c.in.Configurations {
		for _, m := range g.Condition.DeviceModelIDs {
			out = append(out, m.UUID())
		}
	}
	for _, u := range c.in.Unsupported {
		out = append(out, u.DeviceModelID.UUID())
	}
	return out
}

// foundRows are the ids of the rows lockReferred locked, apart for each table: the rows of
// two tables may have one id.
type foundRows struct {
	references map[recipe.ReferenceKind]map[uuid.UUID]struct{}
	models     map[uuid.UUID]struct{}
}

func idSet[I interface{ UUID() uuid.UUID }](ids []I) map[uuid.UUID]struct{} {
	out := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		out[id.UUID()] = struct{}{}
	}
	return out
}

// missing names the first item of the revision whose row was not found.
func (c createSpec) missing(found foundRows) error {
	absent := func(id uuid.UUID) bool {
		_, ok := found.models[id]
		return !ok
	}
	for _, r := range c.content.references {
		id, _ := r.Reference.ID()
		if _, ok := found.references[r.Kind][id]; !ok {
			return invalid(c.op, c.item(r)+" does not exist")
		}
	}
	for _, g := range c.in.Configurations {
		if slices.ContainsFunc(g.Condition.DeviceModelIDs, func(m devicemodelentity.DeviceModelID) bool { return absent(m.UUID()) }) {
			return invalid(c.op, "configurations."+g.Name+": a device model does not exist")
		}
	}
	for i, u := range c.in.Unsupported {
		if absent(u.DeviceModelID.UUID()) {
			return invalid(c.op, fmt.Sprintf("unsupported.%d: the device model does not exist", i))
		}
	}
	return nil
}

// item is where the input names a reference, as the checks of a revision write it.
func (c createSpec) item(r reference) string {
	switch {
	case r.configuration >= 0:
		return "configurations." + c.in.Configurations[r.configuration].Name + ": " + r.Path
	case strings.HasPrefix(r.Path, "inputs."):
		return r.Path
	}
	return "common: " + r.Path
}

// writtenRevision is a revision insertRevision wrote; configurations are in the order of the
// input.
type writtenRevision struct {
	id             recipeentity.RevisionID
	configurations []recipeentity.ConfigurationID
}

// insertRevision writes a revision of the recipe and makes it current.
func (c createSpec) insertRevision(ctx context.Context, tx pgx.Tx, id recipeentity.RecipeID, number int32) (writtenRevision, error) {
	q := c.s.q
	revision, err := q.CreateRevision(ctx, tx, sqlgen.CreateRevisionParams{
		RecipeID: id, Number: number, CommonSettings: c.content.common, Inputs: c.content.inputs,
	})
	if err != nil {
		return writtenRevision{}, err
	}
	if err := q.SetCurrentRevision(ctx, tx, sqlgen.SetCurrentRevisionParams{ID: id, RevisionID: &revision}); err != nil {
		return writtenRevision{}, err
	}
	configurations := make([]recipeentity.ConfigurationID, len(c.in.Configurations))
	for i, g := range c.in.Configurations {
		p := sqlgen.CreateConfigurationParams{
			RevisionID: revision, Name: g.Name, Rank: g.Order, Settings: c.content.configurations[i],
			DeviceCondition: string(g.Condition.Type),
		}
		if g.Condition.MinMemory != nil {
			n, err := strconv.ParseInt(g.Condition.MinMemory.Expr, 10, 64)
			if err != nil {
				return writtenRevision{}, fmt.Errorf("read the minimum memory: %w", err)
			}
			p.MinDeviceMemory = pgtype.Int8{Int64: n, Valid: true}
		}
		if configurations[i], err = q.CreateConfiguration(ctx, tx, p); err != nil {
			return writtenRevision{}, err
		}
		if err := c.insertSupports(ctx, tx, sqlgen.CreateDeviceSupportParams{
			RevisionID: revision, ConfigurationID: &configurations[i],
		}, g.Condition); err != nil {
			return writtenRevision{}, err
		}
	}
	for _, u := range c.in.Unsupported {
		if err := q.CreateUnsupportedDevice(ctx, tx, sqlgen.CreateUnsupportedDeviceParams{
			RevisionID: revision, DeviceModelID: &u.DeviceModelID, Reason: pgtype.Text{String: u.Reason, Valid: true},
		}); err != nil {
			return writtenRevision{}, err
		}
	}
	for _, r := range c.content.references {
		if err := q.CreateReference(ctx, tx, referenceParams(revision, configurations, r)); err != nil {
			return writtenRevision{}, err
		}
	}
	return writtenRevision{id: revision, configurations: configurations}, nil
}

// insertSupports writes the unverified supports of a configuration: one for each model of a
// named condition, one with no model for a CPU condition, none for a generic one.
func (c createSpec) insertSupports(ctx context.Context, tx pgx.Tx, p sqlgen.CreateDeviceSupportParams, d recipe.DeviceCondition) error {
	var models []*devicemodelentity.DeviceModelID
	switch d.Type {
	case recipe.ConditionNamed:
		for _, m := range d.DeviceModelIDs {
			models = append(models, &m)
		}
	case recipe.ConditionCPU:
		models = append(models, nil)
	case recipe.ConditionGeneric:
	}
	for _, m := range models {
		p.DeviceModelID = m
		if err := c.s.q.CreateDeviceSupport(ctx, tx, p); err != nil {
			return err
		}
	}
	return nil
}

// referenceParams puts the id in the column of its kind.
func referenceParams(revision recipeentity.RevisionID, configurations []recipeentity.ConfigurationID, r reference) sqlgen.CreateReferenceParams {
	p := sqlgen.CreateReferenceParams{RevisionID: revision, Location: r.Path, Kind: string(r.Kind)}
	if r.configuration >= 0 {
		p.ConfigurationID = &configurations[r.configuration]
	}
	id, _ := r.Reference.ID()
	switch r.Kind {
	case recipe.ReferenceImage:
		v := entity.NewID[entity.ImageKind](id)
		p.ImageID = &v
	case recipe.ReferenceRuntimeVariant:
		v := entity.NewID[entity.RuntimeVariantKind](id)
		p.RuntimeVariantID = &v
	case recipe.ReferenceRuntimeVariantPreset:
		v := entity.NewID[entity.RuntimeVariantPresetKind](id)
		p.RuntimeVariantPresetID = &v
	case recipe.ReferenceVFolder:
		v := entity.NewID[entity.VFolderKind](id)
		p.VfolderID = &v
	case recipe.ReferenceIngressGatewayGroup:
		v := entity.NewID[ingressgatewaygroupentity.Kind](id)
		p.IngressGatewayGroupID = &v
	}
	return p
}

// Record writes the first state of the recipe.
func (c createSpec) Record(ctx context.Context, tx pgx.Tx, v recipe.Recipe) error {
	return c.s.std.History.RecordState(ctx, tx, history.StateChange{Target: v.ID.Runtime(), To: v.State})
}

func (createSpec) Target(v recipe.Recipe) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(recipe.Recipe) []entity.RuntimeID { return []entity.RuntimeID{c.scope} }

func (c createSpec) Preconditions() []row.Precondition {
	if c.in.ScopeType == recipe.ScopePublic {
		return nil
	}
	return []row.Precondition{scopeReady{c: c}}
}

// scopeReady refuses a recipe of a project or a user that is not ready.
type scopeReady struct{ c createSpec }

func (p scopeReady) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	// Before the scope row, not by the foreign key of the insert after it.
	if _, err := p.c.s.q.LockRecipeCreator(ctx, tx, p.c.creator); err != nil {
		return false, translate(p.c.op, err)
	}
	var state string
	var err error
	if p.c.in.ScopeType == recipe.ScopeProject {
		state, err = p.c.s.q.GetRecipeProjectState(ctx, tx, *p.c.in.ProjectID)
	} else {
		state, err = p.c.s.q.GetRecipeUserState(ctx, tx, *p.c.in.UserID)
	}
	if err != nil {
		return false, translate(p.c.op, err)
	}
	return lifecycle.State(state) != lifecycle.StateReady, nil
}

func (scopeReady) Err() error {
	return errcode.NewEntity(recipe.Type(), errcode.Create, errcode.Conflict).WithMsg("the project or the user is not ready")
}

func textOf(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

// checkRequiredSlots refuses the settings of a revision that ask a required slot as 0.
func (s *Store) checkRequiredSlots(ctx context.Context, tx pgx.Tx, op errcode.Operation, in recipe.CreateInput) error {
	slots, err := s.q.ListSuggestionSlotTypes(ctx, tx)
	if err != nil {
		return db.TranslateError(err, recipe.Type(), op)
	}
	var required []string
	for _, v := range slots {
		if v.Required {
			required = append(required, v.SlotName)
		}
	}
	why, err := recipe.RequiredSlotRefusal(required, in.Common, in.Configurations)
	if err != nil {
		return err
	}
	if why != "" {
		return errcode.NewEntity(recipe.Type(), op, errcode.InvalidInput).WithMsg(why)
	}
	return nil
}
