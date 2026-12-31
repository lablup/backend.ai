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
	"github.com/lablup/backend.ai/internal/domain/rbac"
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
	// ListsFrontends is a request that lists ingress frontends: the route port of the recipe is
	// left out.
	ListsFrontends bool
	// Record is what the add of a revision asks and is recorded as, when the start is refused
	// or its read fails. nil is the update of the deployment, or the create of the kind.
	Record *rbac.SingleRequirement
}

// Started is what Settle gives.
type Started struct {
	Recipe          recipeentity.Start
	ResourceGroupID entity.ResourceGroupID
	// Settings are the final settings, with the device model of the combination.
	Settings Settings
}

// Operation is the operation of the errors of a start: the add of a revision updates its
// deployment.
func (in StartInput) Operation() errcode.Operation {
	if in.DeploymentID != nil {
		return errcode.Update
	}
	return errcode.Create
}

func (in StartInput) refusal(msg string) error {
	return errcode.NewEntity(Type(), in.Operation(), errcode.InvalidInput).WithMsg(msg)
}

// Configuration returns the configuration of the revision the input names, nil when it names
// none.
func (in StartInput) Configuration(revision SavedRevision) (*SavedConfiguration, error) {
	if in.ConfigurationID == nil {
		return nil, nil
	}
	i := slices.IndexFunc(revision.Configurations, func(c SavedConfiguration) bool { return c.ID == *in.ConfigurationID })
	if i < 0 {
		return nil, in.refusal("the revision has no such run configuration")
	}
	return &revision.Configurations[i], nil
}

// Device returns the device model the request names: that of the input and those written on a
// request of the settings. Every GPU kernel of a create gets one model, so two are refused.
func (in StartInput) Device() (*devicemodelentity.DeviceModelID, error) {
	out := in.DeviceModelID
	for _, ref := range writtenDevices(in.Written) {
		id, ok := ref.ID()
		if !ok {
			continue
		}
		named := entity.NewID[devicemodelentity.Kind](id)
		if out != nil && *out != named {
			return nil, in.refusal("the request names two device models")
		}
		out = &named
	}
	return out, nil
}

// writtenDevices are the device models written on the requests of the settings.
func writtenDevices(s Settings) []*Reference {
	var all []*Reference
	switch s := s.(type) {
	case *SessionSettings:
		all = append(all, s.DeviceModelID)
		for _, g := range s.KernelGroups {
			all = append(all, g.DeviceModelID)
		}
	case *DeploymentSettings:
		if r := s.InitialRevision; r != nil {
			all = append(all, r.DeviceModelID)
		}
	case *ModelDeploymentSettings:
		if r := s.InitialRevision; r != nil {
			all = append(all, r.DeviceModelID)
		}
	}
	return slices.DeleteFunc(all, func(r *Reference) bool { return r == nil })
}

// Settle takes the first suggestion that has what the input names and merges its configuration
// with the request and the values of the user. It never takes another combination than the named one: with no such
// suggestion the error tells why.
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
	for _, s := range got.Suggested {
		if !matches(s.Combination) {
			continue
		}
		configuration := got.Revision.Configurations[slices.IndexFunc(got.Revision.Configurations,
			func(c SavedConfiguration) bool { return c.Name == s.Configuration })]
		gpu := got.GPUKernels[Combination{ResourceGroupID: s.ResourceGroupID, Configuration: s.Configuration}]
		return in.settle(got.Revision, configuration, s.Combination, gpu)
	}
	var refused []Refusal
	for _, r := range got.Refused {
		if (name == "" || r.Configuration == name) &&
			(in.ResourceGroupID == nil || r.ResourceGroupID == *in.ResourceGroupID) {
			refused = append(refused, r)
		}
	}
	return none, in.refusal(noCombination(got.Excluded, refused, name, matches))
}

// DeviceMismatch is why the GPU kernels of a configuration do not fit its device condition,
// empty when they do. gpu is one value of SuggestResult.GPUKernels.
func DeviceMismatch(condition DeviceCondition, gpu []bool) string {
	switch asks := slices.Contains(gpu, true); {
	case condition.Type == ConditionCPU && asks:
		return "a CPU configuration requests no GPU"
	case condition.Type != ConditionCPU && !asks:
		return "a configuration for a GPU requests one"
	}
	return ""
}

// settle merges the chosen combination. gpu tells which kernel groups get its device model.
func (in StartInput) settle(revision SavedRevision, configuration SavedConfiguration, chosen Combination, gpu []bool) (Started, error) {
	var none Started
	merged, err := Merge(MergeInput{
		Common: revision.Common, Configuration: configuration.Settings, Inputs: revision.Inputs,
		Values: in.Values, Request: in.Written, RevisionOnly: in.DeploymentID != nil, ListsFrontends: in.ListsFrontends,
	})
	if err != nil {
		return none, err
	}
	if len(merged.Missing) > 0 {
		return none, in.refusal("required values are missing: " + strings.Join(merged.Missing, ", "))
	}
	if chosen.DeviceModelID.UUID() != uuid.Nil {
		setDevice(merged.Settings, chosen.DeviceModelID, gpu)
	}
	return Started{
		Recipe: recipeentity.Start{RecipeID: in.RecipeID, Source: recipeentity.Source{
			RevisionID: &revision.ID, ConfigurationID: &configuration.ID, ChangedFields: merged.Changed,
		}},
		ResourceGroupID: chosen.ResourceGroupID,
		Settings:        merged.Settings,
	}, nil
}

// noCombination is the message of the refusal of a start no suggestion fits, with the reasons of the exclusions
// and refusals that have what the input names. It names no resource group and no image.
func noCombination(excluded []Exclusion, refused []Refusal, name string, matches func(Combination) bool) string {
	var told []string
	tell := func(text string) {
		if !slices.Contains(told, text) {
			told = append(told, text)
		}
	}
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
			tell(text)
		}
	}
	for _, r := range refused {
		tell(r.Configuration + ": " + r.Reason)
	}
	msg := "no combination of the recipe can start"
	if len(told) > 0 {
		msg = fmt.Sprintf("%s: %s", msg, strings.Join(told, "; "))
	}
	return msg
}

// setDevice puts the device model on each request of a GPU kernel that names none. gpu is as
// SuggestResult.GPUKernels.
func setDevice(s Settings, id devicemodelentity.DeviceModelID, gpu []bool) {
	put := func(device **Reference, i int) {
		if i < len(gpu) && gpu[i] && *device == nil {
			*device = new(NewReference(id.UUID()))
		}
	}
	switch s := s.(type) {
	case *SessionSettings:
		if len(s.KernelGroups) == 0 {
			put(&s.DeviceModelID, 0)
		}
		for i := range s.KernelGroups {
			put(&s.KernelGroups[i].DeviceModelID, i)
		}
	case *DeploymentSettings:
		if r := s.InitialRevision; r != nil {
			put(&r.DeviceModelID, 0)
		}
	case *ModelDeploymentSettings:
		if r := s.InitialRevision; r != nil {
			put(&r.DeviceModelID, 0)
		}
	}
}
