package recipe

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// StartInput is what a create from a recipe is settled from. It is the same for every kind.
type StartInput struct {
	// SuggestInput names the recipe, the revision and the project or the deployment.
	SuggestInput
	// Kind is the kind of the workload the create makes.
	Kind Kind
	// Owner is the user whose resource groups, profiles and limits apply, when it is not the
	// acting user.
	Owner *entity.UserID
	// ConfigurationID, DeviceModelID and ResourceGroupID are the combination the request names;
	// nil takes that of the first suggestion.
	ConfigurationID *recipeentity.ConfigurationID
	DeviceModelID   *devicemodelentity.DeviceModelID
	ResourceGroupID *entity.ResourceGroupID
	// Written is what the request writes beside the combination, nil for nothing.
	Written Settings
	// Values are the JSON values of the user, by input name.
	Values map[string]jsontext.Value
}

// Started is what Settle gives.
type Started struct {
	Recipe          recipeentity.Start
	ResourceGroupID entity.ResourceGroupID
	// Settings are the final settings, with the device model of the combination.
	Settings Settings
}

func startRefusal(msg string) error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.InvalidInput).WithMsg(msg)
}

// Configuration returns the configuration of the revision the input names, nil when it names
// none.
func (in StartInput) Configuration(revision SavedRevision) (*SavedConfiguration, error) {
	if in.ConfigurationID == nil {
		return nil, nil
	}
	i := slices.IndexFunc(revision.Configurations, func(c SavedConfiguration) bool { return c.ID == *in.ConfigurationID })
	if i < 0 {
		return nil, startRefusal("the revision has no such run configuration")
	}
	return &revision.Configurations[i], nil
}

// Settle takes the first suggestion that has what the input names and merges its configuration
// with the request and the values of the user. It never takes another combination than the
// named one: with no such suggestion the error tells why.
func Settle(in StartInput, got SuggestResult) (Started, error) {
	var none Started
	named, err := in.Configuration(got.Revision)
	if err != nil {
		return none, err
	}
	name := ""
	if named != nil {
		name = named.Name
	}
	matches := func(c Combination) bool {
		return (name == "" || c.Configuration == name) &&
			(in.DeviceModelID == nil || c.DeviceModelID == *in.DeviceModelID) &&
			(in.ResourceGroupID == nil || c.ResourceGroupID == *in.ResourceGroupID)
	}
	i := slices.IndexFunc(got.Suggested, func(s Suggestion) bool { return matches(s.Combination) })
	if i < 0 {
		return none, noCombination(got.Excluded, name, matches)
	}
	chosen := got.Suggested[i].Combination
	configuration := got.Revision.Configurations[slices.IndexFunc(got.Revision.Configurations,
		func(c SavedConfiguration) bool { return c.Name == chosen.Configuration })]
	merged, err := Merge(MergeInput{
		Common: got.Revision.Common, Configuration: configuration.Settings, Inputs: got.Revision.Inputs,
		Values: in.Values, Request: in.Written, RevisionOnly: in.DeploymentID != nil,
	})
	if err != nil {
		return none, err
	}
	if len(merged.Missing) > 0 {
		return none, startRefusal("required values are missing: " + strings.Join(merged.Missing, ", "))
	}
	if chosen.DeviceModelID.UUID() != uuid.Nil {
		if !setDevice(merged.Settings, chosen.DeviceModelID) && in.DeviceModelID != nil {
			return none, startRefusal("deviceModelId needs a request of a GPU")
		}
	}
	return Started{
		Recipe: recipeentity.Start{RecipeID: in.RecipeID, Source: recipeentity.Source{
			RevisionID: &got.Revision.ID, ConfigurationID: &configuration.ID, ChangedFields: merged.Changed,
		}},
		ResourceGroupID: chosen.ResourceGroupID,
		Settings:        merged.Settings,
	}, nil
}

// noCombination is the refusal of a start no suggestion fits, with the reasons of the exclusions
// that have what the input names. It names no resource group and no image.
func noCombination(excluded []Exclusion, name string, matches func(Combination) bool) error {
	var told []string
	for _, x := range excluded {
		// A configuration no group has a device for names the configuration only.
		noDevice := x.ResourceGroupID == (entity.ResourceGroupID{}) && (name == "" || x.Configuration == name)
		if !noDevice && !matches(x.Combination) {
			continue
		}
		for _, r := range x.Reasons {
			text := x.Configuration + ": " + string(r.Type)
			if r.Text != "" {
				text += " (" + r.Text + ")"
			}
			if !slices.Contains(told, text) {
				told = append(told, text)
			}
		}
	}
	msg := "no combination of the recipe can start"
	if len(told) > 0 {
		msg = fmt.Sprintf("%s: %s", msg, strings.Join(told, "; "))
	}
	return startRefusal(msg)
}

// setDevice puts the device model on each request of a GPU that names none, and reports whether
// there is one. A request that writes no slot takes them from the session profiles.
func setDevice(s Settings, id devicemodelentity.DeviceModelID) bool {
	asks := func(slots []Slot) bool {
		return len(slots) == 0 || slices.ContainsFunc(slots, func(v Slot) bool {
			return (v.SlotName == slotCudaMem || v.SlotName == slotCudaShares || v.SlotName == slotCudaDevice) && v.Quantity != "0"
		})
	}
	found := false
	put := func(device **Reference, slots []Slot) {
		if !asks(slots) {
			return
		}
		found = true
		if *device == nil {
			*device = new(NewReference(id.UUID()))
		}
	}
	switch s := s.(type) {
	case *SessionSettings:
		if len(s.KernelGroups) == 0 {
			put(&s.DeviceModelID, s.Resources)
		}
		for i := range s.KernelGroups {
			put(&s.KernelGroups[i].DeviceModelID, s.KernelGroups[i].Resources)
		}
	case *DeploymentSettings:
		if r := s.InitialRevision; r != nil {
			put(&r.DeviceModelID, r.ResourceSlots)
		}
	case *ModelDeploymentSettings:
		if r := s.InitialRevision; r != nil {
			put(&r.DeviceModelID, r.ResourceSlots)
		}
	}
	return found
}
