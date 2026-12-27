package recipesrest

import (
	"encoding/json"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/recipes/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func idOf[K entity.Kind](p *openapi_types.UUID) *entity.ID[K] {
	if p == nil {
		return nil
	}
	id := entity.NewID[K](*p)
	return &id
}

func optID[K entity.Kind](id *entity.ID[K]) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}

func deviceModelID(id openapi_types.UUID) devicemodelentity.DeviceModelID {
	return entity.NewID[devicemodelentity.Kind](id)
}

// createInput converts the body of a create. The configurations take their order from their
// place in the list.
func createInput(b gen.CreateRecipeInput) (recipe.CreateInput, error) {
	out := recipe.CreateInput{
		Name: b.Name, Description: b.Description, Kind: recipe.Kind(b.Kind),
		ProjectID: idOf[entity.ProjectKind](b.Scope.ProjectId), UserID: idOf[entity.UserKind](b.Scope.UserId),
	}
	if err := recipeapi.SetScope(&out, b.Scope.Public); err != nil {
		return out, err
	}
	var err error
	if out.Common, err = recipeapi.CommonSettings(out.Kind, b.CommonSettings); err != nil {
		return out, err
	}
	if b.Inputs != nil {
		for _, in := range *b.Inputs {
			out.Inputs = append(out.Inputs, inputItem(in))
		}
	}
	for i, c := range b.Configurations {
		g := recipe.Configuration{Name: c.Name, Order: int32(i), Condition: condition(c.DeviceCondition)}
		if c.Settings != nil {
			if g.Settings, err = recipeapi.ConfigurationSettings(out.Kind, c.Name, *c.Settings); err != nil {
				return out, err
			}
		}
		out.Configurations = append(out.Configurations, g)
	}
	if b.UnsupportedDevices != nil {
		for _, u := range *b.UnsupportedDevices {
			out.Unsupported = append(out.Unsupported, recipe.UnsupportedDevice{
				DeviceModelID: deviceModelID(u.DeviceModelId), Reason: u.Reason,
			})
		}
	}
	return out, nil
}

func inputItem(in gen.RecipeInputItemInput) recipe.Input {
	out := recipe.Input{
		Name: in.Name, Type: recipe.InputType(in.Type),
		Target: recipe.Target{Environ: in.Target.Environ, MountDestination: in.Target.MountDestination},
	}
	if in.Required != nil {
		out.Required = *in.Required
	}
	if in.Options != nil {
		out.Options = *in.Options
	}
	if in.Default != nil {
		out.Default = []byte(*in.Default)
	}
	if id := in.DefaultVfolderId; id != nil {
		out.DefaultVFolderID = new(recipe.NewReference(*id))
	}
	if id := in.Target.RuntimeVariantPresetId; id != nil {
		out.Target.RuntimeVariantPresetID = new(recipe.NewReference(*id))
	}
	return out
}

func condition(in gen.RecipeDeviceConditionInput) recipe.DeviceCondition {
	out := recipe.DeviceCondition{Type: recipe.ConditionType(in.Type)}
	if in.DeviceModelIds != nil {
		for _, id := range *in.DeviceModelIds {
			out.DeviceModelIDs = append(out.DeviceModelIDs, deviceModelID(id))
		}
	}
	if in.MinMemory != nil {
		out.MinMemory = &recipe.Size{Expr: in.MinMemory.Expr}
	}
	return out
}

// response converts a recipe with its current revision. The settings are without the images
// they refer to; an image or a default folder has its id only when the caller may read it, as
// the READ of a recipe gives the READ of neither.
func response(v recipe.Recipe, readable references) (gen.Recipe, error) {
	out := gen.Recipe{
		Id: v.ID.UUID(), Name: v.Name, Description: v.Description, Kind: gen.RecipeKind(v.Kind),
		ScopeType: gen.RecipeScopeType(v.ScopeType), State: gen.RecipeState(v.State),
		ProjectId: optID(v.ProjectID), UserId: optID(v.UserID), CreatorId: optID(v.CreatorID),
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, DeletedAt: v.DeletedAt,
	}
	var err error
	out.CurrentRevision, err = revisionResponse(v.Revision, readable)
	return out, err
}

func revisionResponse(v recipe.SavedRevision, readable references) (gen.RecipeRevision, error) {
	out := gen.RecipeRevision{
		Id: v.ID.UUID(), RevisionNumber: int(v.Number), CreatedAt: v.CreatedAt,
		Inputs:         make([]gen.RecipeInputItem, len(v.Inputs)),
		Configurations: make([]gen.RecipeConfiguration, len(v.Configurations)),
		DeviceSupports: make([]gen.RecipeDeviceSupport, len(v.Supports)),
		Images:         readable.imageResponses(v.Common),
	}
	common, err := recipeapi.Settings(v.Common)
	if err != nil {
		return out, err
	}
	out.CommonSettings = json.RawMessage(common)
	for i, in := range v.Inputs {
		out.Inputs[i] = inputResponse(in, readable)
	}
	for i, c := range v.Configurations {
		if out.Configurations[i], err = configurationResponse(c, readable); err != nil {
			return out, err
		}
	}
	for i, s := range v.Supports {
		out.DeviceSupports[i] = supportResponse(s)
	}
	return out, nil
}

func inputResponse(in recipe.Input, readable references) gen.RecipeInputItem {
	out := gen.RecipeInputItem{
		Name: in.Name, Type: gen.RecipeInputType(in.Type), Required: in.Required,
		Options: append([]string{}, in.Options...),
		Target:  gen.RecipeInputTarget{Environ: in.Target.Environ, MountDestination: in.Target.MountDestination},
	}
	if id, ok := recipeapi.DefaultFolder(in); ok && readable.folders[id] {
		out.DefaultVfolderId = &id
	}
	if in.Default != nil {
		v := json.RawMessage(in.Default)
		out.Default = &v
	}
	if p := in.Target.RuntimeVariantPresetID; p != nil {
		if id, ok := p.ID(); ok {
			out.Target.RuntimeVariantPresetId = &id
		}
	}
	return out
}

func configurationResponse(c recipe.SavedConfiguration, readable references) (gen.RecipeConfiguration, error) {
	out := gen.RecipeConfiguration{
		Id: c.ID.UUID(), Name: c.Name, Order: int(c.Order), Images: readable.imageResponses(c.Settings),
		DeviceCondition: gen.RecipeDeviceCondition{
			Type:           gen.RecipeDeviceConditionType(c.Condition.Type),
			DeviceModelIds: make([]openapi_types.UUID, len(c.Condition.DeviceModelIDs)),
		},
	}
	settings, err := recipeapi.Settings(c.Settings)
	if err != nil {
		return out, err
	}
	out.Settings = json.RawMessage(settings)
	for i, m := range c.Condition.DeviceModelIDs {
		out.DeviceCondition.DeviceModelIds[i] = m.UUID()
	}
	if m := c.Condition.MinMemory; m != nil {
		n, err := session.ParseSize(errcode.Read, m.Expr)
		if err != nil {
			return out, err
		}
		out.DeviceCondition.MinMemory = &gen.BinarySizeInfo{Expr: session.SizeBytes(n), Display: session.FormatSize(n)}
	}
	return out, nil
}

func supportResponse(s recipe.DeviceSupport) gen.RecipeDeviceSupport {
	out := gen.RecipeDeviceSupport{
		Id: s.ID.UUID(), Status: gen.RecipeDeviceSupportStatus(s.Status), DeviceModelId: optID(s.DeviceModelID),
		Reason: s.Reason, VerifiedById: optID(s.VerifiedBy), VerifiedAt: s.VerifiedAt,
	}
	if s.ConfigurationID != nil {
		v := s.ConfigurationID.UUID()
		out.ConfigurationId = &v
	}
	return out
}
