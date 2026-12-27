package resolver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// recipeResolvers is the part of the Resolver the Recipe resolvers read: its Ops field and, in
// addNodeLoaders, its node loaders.
type recipeResolvers struct {
	// Recipes runs the operations of the recipe. UseRecipes sets it.
	Recipes recipeapi.Ops
}

// UseRecipes sets the Ops of the recipe.
func (r *Resolver) UseRecipes(ops recipeapi.Ops) { r.Recipes = ops }

// The GraphQL type names of the recipe and of the rows of its revision. The id of a row is the
// pair of the recipe and the row.
const (
	recipeTypeName              = "Recipe"
	recipeRevisionTypeName      = "RecipeRevision"
	recipeConfigurationTypeName = "RecipeConfiguration"
	recipeDeviceSupportTypeName = "RecipeDeviceSupport"
)

func (*recipeResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[recipeTypeName] = dataloadgen.NewLoader(recipeNodes{r: r, pick: pickRecipe}.read, opts...)
	nodes[recipeRevisionTypeName] = dataloadgen.NewLoader(recipeRowNodes[recipeentity.RevisionKind]{
		r: r, pick: pickRecipeRevision,
		get: func(ctx context.Context, ops recipeapi.Ops, ids []recipeentity.RevisionID) (query.Partial[recipeentity.RevisionID, recipe.RevisionOf], error) {
			return ops.BulkGetRevisions(ctx, ids)
		},
	}.read, opts...)
	nodes[recipeConfigurationTypeName] = dataloadgen.NewLoader(recipeRowNodes[recipeentity.ConfigurationKind]{
		r: r, pick: pickRecipeConfiguration,
		get: func(ctx context.Context, ops recipeapi.Ops, ids []recipeentity.ConfigurationID) (query.Partial[recipeentity.ConfigurationID, recipe.RevisionOf], error) {
			return ops.BulkGetRevisionsByConfiguration(ctx, ids)
		},
	}.read, opts...)
	nodes[recipeDeviceSupportTypeName] = dataloadgen.NewLoader(recipeRowNodes[recipeentity.DeviceSupportKind]{
		r: r, pick: pickRecipeDeviceSupport,
		get: func(ctx context.Context, ops recipeapi.Ops, ids []recipeentity.DeviceSupportID) (query.Partial[recipeentity.DeviceSupportID, recipe.RevisionOf], error) {
			return ops.BulkGetRevisionsByDeviceSupport(ctx, ids)
		},
	}.read, opts...)
}

// recipeRowNodes is the batch function of the loader of one type of a row under a revision,
// current or not.
type recipeRowNodes[F entity.FieldKind] struct {
	r    *Resolver
	pick recipePick
	get  func(context.Context, recipeapi.Ops, []entity.FieldID[F]) (query.Partial[entity.FieldID[F], recipe.RevisionOf], error)
}

// read reads the revisions of the rows of the keys in one bulk get. A row that is missing, is
// of another recipe or whose recipe is unreadable is a nil node and no error.
func (n recipeRowNodes[F]) read(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.FieldID[F]
	for _, k := range keys {
		if id := entity.NewFieldID[F](k.Second); !k.isRow() && !slices.Contains(want, id) {
			want = append(want, id)
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	ops, err := n.r.recipes()
	if err != nil {
		return nil, []error{err}
	}
	res, err := n.get(ctx, ops, want)
	if err != nil {
		return nil, []error{err}
	}
	// The successes come in the order of the ids that did not fail.
	failed := make(map[entity.FieldID[F]]struct{}, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID] = struct{}{}
	}
	found := make(map[uuid.UUID]recipe.RevisionOf, len(res.Successes))
	next := 0
	for _, id := range want {
		if _, ok := failed[id]; !ok && next < len(res.Successes) {
			found[id.UUID()] = res.Successes[next]
			next++
		}
	}
	for i, k := range keys {
		v, ok := found[k.Second]
		if !ok || v.Recipe.ID.UUID() != k.First {
			continue
		}
		revision, err := recipeRevisionNode(v.Recipe.ID, v.Revision)
		if err != nil {
			return nil, []error{err}
		}
		out[i] = n.pick(&gen.Recipe{CurrentRevision: revision}, k)
	}
	return out, nil
}

// recipes returns the recipe Ops, or the error of a resolver the app did not wire.
func (r *Resolver) recipes() (recipeapi.Ops, error) {
	if r.Recipes == nil {
		return nil, errcode.NewEntity(recipe.Type(), errcode.Read, errcode.NotImplemented).WithMsg("the recipe Ops is not wired")
	}
	return r.Recipes, nil
}

func recipeID(id uuid.UUID) recipeentity.RecipeID { return entity.NewID[recipeentity.Kind](id) }

// recipePick returns the node of a key from the recipe of its first id, nil when the recipe
// has no such node.
type recipePick func(v *gen.Recipe, k nodeKey) gen.Node

func pickRecipe(v *gen.Recipe, k nodeKey) gen.Node {
	if !k.isRow() {
		return nil
	}
	return v
}

func pickRecipeRevision(v *gen.Recipe, k nodeKey) gen.Node {
	if v.CurrentRevision.FieldID != k.Second {
		return nil
	}
	return v.CurrentRevision
}

func pickRecipeConfiguration(v *gen.Recipe, k nodeKey) gen.Node {
	for _, c := range v.CurrentRevision.Configurations {
		if c.FieldID == k.Second {
			return c
		}
	}
	return nil
}

func pickRecipeDeviceSupport(v *gen.Recipe, k nodeKey) gen.Node {
	for _, s := range v.CurrentRevision.DeviceSupports {
		if s.FieldID == k.Second {
			return s
		}
	}
	return nil
}

// recipeNodes is the batch function of the loader of one type of a recipe.
type recipeNodes struct {
	r    *Resolver
	pick recipePick
}

// read reads the recipes of the keys in one bulk get. A recipe that is missing or unreadable
// is a nil node and no error.
func (n recipeNodes) read(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	seen := make(map[uuid.UUID]struct{}, len(keys))
	var want []recipeentity.RecipeID
	for _, k := range keys {
		if _, ok := seen[k.First]; !ok {
			seen[k.First] = struct{}{}
			want = append(want, recipeID(k.First))
		}
	}
	ops, err := n.r.recipes()
	if err != nil {
		return nil, []error{err}
	}
	res, err := ops.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Recipe, len(res.Successes))
	for _, v := range res.Successes {
		node, err := recipeNode(v)
		if err != nil {
			return nil, []error{err}
		}
		found[v.ID.UUID()] = node
	}
	out := make([]gen.Node, len(keys))
	for i, k := range keys {
		if v, ok := found[k.First]; ok {
			out[i] = n.pick(v, k)
		}
	}
	return out, nil
}

// recipeNode converts a recipe with its current revision. The project, the users and the
// device models are the stubs that carry the id; their resolvers read the node of the id.
func recipeNode(v recipe.Recipe) (*gen.Recipe, error) {
	out := &gen.Recipe{
		ID:          compat.EncodeID(recipeTypeName, v.ID),
		EntityID:    v.ID.UUID(),
		Name:        v.Name,
		Description: v.Description,
		Kind:        templateEnum[gen.RecipeKind](string(v.Kind)),
		ScopeType:   templateEnum[gen.RecipeScopeType](string(v.ScopeType)),
		State:       templateEnum[gen.RecipeState](string(v.State)),
		CreatedAt:   v.CreatedAt,
		UpdatedAt:   v.UpdatedAt,
		DeletedAt:   v.DeletedAt,
	}
	if v.ProjectID != nil {
		out.Project = &gen.Project{EntityID: v.ProjectID.UUID()}
	}
	if v.UserID != nil {
		out.User = &gen.User{EntityID: v.UserID.UUID()}
	}
	if v.CreatorID != nil {
		out.Creator = &gen.User{EntityID: v.CreatorID.UUID()}
	}
	var err error
	out.CurrentRevision, err = recipeRevisionNode(v.ID, v.Revision)
	return out, err
}

func recipeRevisionNode(id recipeentity.RecipeID, v recipe.SavedRevision) (*gen.RecipeRevision, error) {
	out := &gen.RecipeRevision{
		ID:             compat.EncodePairID(recipeRevisionTypeName, id.UUID(), v.ID.UUID()),
		FieldID:        v.ID.UUID(),
		RevisionNumber: int(v.Number),
		CreatedAt:      v.CreatedAt,
		Inputs:         make([]*gen.RecipeInputItem, len(v.Inputs)),
		Configurations: make([]*gen.RecipeConfiguration, len(v.Configurations)),
		DeviceSupports: make([]*gen.RecipeDeviceSupport, len(v.Supports)),
		Images:         recipeImageReferences(v.Common),
	}
	common, err := recipeapi.Settings(v.Common)
	if err != nil {
		return nil, err
	}
	out.CommonSettings = json.RawMessage(common)
	for i, in := range v.Inputs {
		out.Inputs[i] = recipeInputNode(in)
	}
	for i, c := range v.Configurations {
		if out.Configurations[i], err = recipeConfigurationNode(id, c); err != nil {
			return nil, err
		}
	}
	for i, s := range v.Supports {
		out.DeviceSupports[i] = recipeDeviceSupportNode(id, s)
	}
	return out, nil
}

func recipeInputNode(in recipe.Input) *gen.RecipeInputItem {
	out := &gen.RecipeInputItem{
		Name: in.Name, Type: templateEnum[gen.RecipeInputType](string(in.Type)), Required: in.Required,
		Options: append([]string{}, in.Options...),
		Target:  &gen.RecipeInputTarget{Environ: in.Target.Environ, MountDestination: in.Target.MountDestination},

		DefaultVfolder: recipeDefaultFolder(in),
	}
	if in.Default != nil {
		out.Default = json.RawMessage(in.Default)
	}
	if p := in.Target.RuntimeVariantPresetID; p != nil {
		if id, ok := p.ID(); ok {
			out.Target.RuntimeVariantPresetID = &id
		}
	}
	return out
}

func recipeConfigurationNode(id recipeentity.RecipeID, c recipe.SavedConfiguration) (*gen.RecipeConfiguration, error) {
	settings, err := recipeapi.Settings(c.Settings)
	if err != nil {
		return nil, err
	}
	condition := &gen.RecipeDeviceCondition{
		Type:         templateEnum[gen.RecipeDeviceConditionType](string(c.Condition.Type)),
		DeviceModels: make([]*gen.DeviceModel, len(c.Condition.DeviceModelIDs)),

		DeviceModelIds: make([]uuid.UUID, len(c.Condition.DeviceModelIDs)),
	}
	for i, m := range c.Condition.DeviceModelIDs {
		condition.DeviceModels[i] = &gen.DeviceModel{EntityID: m.UUID()}
		condition.DeviceModelIds[i] = m.UUID()
	}
	if m := c.Condition.MinMemory; m != nil {
		n, err := session.ParseSize(errcode.Read, m.Expr)
		if err != nil {
			return nil, err
		}
		condition.MinMemory = &gen.BinarySizeInfo{Expr: session.SizeBytes(n), Display: session.FormatSize(n)}
	}
	return &gen.RecipeConfiguration{
		ID:              compat.EncodePairID(recipeConfigurationTypeName, id.UUID(), c.ID.UUID()),
		FieldID:         c.ID.UUID(),
		Name:            c.Name,
		Order:           int(c.Order),
		Settings:        json.RawMessage(settings),
		DeviceCondition: condition,
		Images:          recipeImageReferences(c.Settings),
	}, nil
}

func recipeDeviceSupportNode(id recipeentity.RecipeID, s recipe.DeviceSupport) *gen.RecipeDeviceSupport {
	out := &gen.RecipeDeviceSupport{
		ID:         compat.EncodePairID(recipeDeviceSupportTypeName, id.UUID(), s.ID.UUID()),
		FieldID:    s.ID.UUID(),
		Status:     templateEnum[gen.RecipeDeviceSupportStatus](string(s.Status)),
		Reason:     s.Reason,
		VerifiedAt: s.VerifiedAt,
	}
	if s.ConfigurationID != nil {
		v := s.ConfigurationID.UUID()
		out.ConfigurationID = &v
	}
	if s.DeviceModelID != nil {
		out.DeviceModel = &gen.DeviceModel{EntityID: s.DeviceModelID.UUID()}
	}
	if s.VerifiedBy != nil {
		out.VerifiedBy = &gen.User{EntityID: s.VerifiedBy.UUID()}
	}
	return out
}

// recipeCreateInput converts the input of a create. The configurations take their order from
// their place in the list.
func recipeCreateInput(ctx context.Context, in gen.CreateRecipeInput) (recipe.CreateInput, error) {
	out := recipe.CreateInput{
		Name: in.Name, Description: in.Description, Kind: recipe.Kind(strings.ToLower(string(in.Kind))),
		ProjectID: idPtr[entity.ProjectKind](in.Scope.ProjectID), UserID: idPtr[entity.UserKind](in.Scope.UserID),
	}
	if err := recipeapi.SetScope(&out, in.Scope.Public); err != nil {
		return out, err
	}
	written := writtenInput(ctx)
	common, err := recipeWrittenSettings(errcode.Create, written.field("commonSettings"), in.CommonSettings, "common: ")
	if err != nil {
		return out, err
	}
	if out.Common, err = recipeapi.CommonSettings(out.Kind, common); err != nil {
		return out, err
	}
	if out.Inputs, err = recipeInputs(errcode.Create, in.Inputs, written.field("inputs")); err != nil {
		return out, err
	}
	for i, c := range in.Configurations {
		g := recipe.Configuration{Name: c.Name, Order: int32(i), Condition: recipeCondition(c.DeviceCondition)}
		if c.Settings != nil {
			raw, err := recipeWrittenSettings(errcode.Create, written.field("configurations").item(i).field("settings"), c.Settings, "configurations."+c.Name+": ")
			if err != nil {
				return out, err
			}
			if g.Settings, err = recipeapi.ConfigurationSettings(out.Kind, c.Name, raw); err != nil {
				return out, err
			}
		}
		out.Configurations = append(out.Configurations, g)
	}
	out.Unsupported = recipeUnsupported(in.UnsupportedDevices)
	return out, nil
}

// recipeWrittenSettings is the settings of the item of path as the request wrote them; decoded
// is the value the resolver got.
func recipeWrittenSettings(op errcode.Operation, written writtenValue, decoded any, path string) ([]byte, error) {
	raw, err := json.Marshal(decoded)
	if err != nil {
		return nil, recipeapi.InputError(op, path+err.Error())
	}
	out, err := written.json(raw)
	if err != nil {
		return nil, recipeapi.InputError(op, path+err.Error())
	}
	return out, nil
}

func recipeInputs(op errcode.Operation, in []*gen.RecipeInputItemInput, written writtenValue) ([]recipe.Input, error) {
	var out []recipe.Input
	for i, v := range in {
		item, err := recipeInput(op, v, written.item(i))
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func recipeUnsupported(in []*gen.UnsupportedRecipeDeviceInput) []recipe.UnsupportedDevice {
	var out []recipe.UnsupportedDevice
	for _, u := range in {
		out = append(out, recipe.UnsupportedDevice{DeviceModelID: deviceModelID(u.DeviceModelID), Reason: u.Reason})
	}
	return out
}

func recipeInput(op errcode.Operation, in *gen.RecipeInputItemInput, written writtenValue) (recipe.Input, error) {
	out := recipe.Input{
		Name: in.Name, Type: recipe.InputType(strings.ToLower(string(in.Type))), Required: in.Required, Options: in.Options,
		Target: recipe.Target{Environ: in.Target.Environ, MountDestination: in.Target.MountDestination},
	}
	if in.Default != nil {
		decoded, err := json.Marshal(in.Default)
		if err != nil {
			return out, recipeapi.InputError(op, "inputs."+in.Name+": "+err.Error())
		}
		if out.Default, err = written.field("default").json(decoded); err != nil {
			return out, recipeapi.InputError(op, "inputs."+in.Name+": "+err.Error())
		}
	}
	if id := in.DefaultVfolderID; id != nil {
		out.DefaultVFolderID = new(recipe.NewReference(*id))
	}
	if id := in.Target.RuntimeVariantPresetID; id != nil {
		out.Target.RuntimeVariantPresetID = new(recipe.NewReference(*id))
	}
	return out, nil
}

func recipeCondition(in *gen.RecipeDeviceConditionInput) recipe.DeviceCondition {
	out := recipe.DeviceCondition{Type: recipe.ConditionType(strings.ToLower(string(in.Type)))}
	for _, id := range in.DeviceModelIds {
		out.DeviceModelIDs = append(out.DeviceModelIDs, deviceModelID(id))
	}
	if in.MinMemory != nil {
		out.MinMemory = &recipe.Size{Expr: in.MinMemory.Expr}
	}
	return out
}

// recipeUser reads the user of a stub; no stub and an unreadable user are nil.
func (r *Resolver) recipeUser(ctx context.Context, stub *gen.User) (*gen.User, error) {
	if stub == nil {
		return nil, nil
	}
	n, err := r.loadNode(ctx, userTypeName, stub.EntityID)
	u, _ := n.(*gen.User)
	return u, err
}

// recipeDeviceModel reads the device model of a stub; no stub and a missing model are nil.
func (r *Resolver) recipeDeviceModel(ctx context.Context, stub *gen.DeviceModel) (*gen.DeviceModel, error) {
	if stub == nil {
		return nil, nil
	}
	n, err := r.loadNode(ctx, deviceModelTypeName, stub.EntityID)
	m, _ := n.(*gen.DeviceModel)
	return m, err
}
