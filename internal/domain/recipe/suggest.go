package recipe

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// SuggestionRequest is what the suggestions of a revision are made from, as already read.
type SuggestionRequest struct {
	Groups         []SuggestionGroup
	Configurations []SuggestionConfiguration
	Unsupported    []UnsupportedDevice
	// Verified holds the supports marked verified; any other one is unverified.
	Verified map[SupportKey]bool
	// Fits holds the fit of each combination. It has to hold one for a combination that nothing
	// else excludes: not the device, not the condition and not a deleted reference. A combination
	// that is excluded needs no placement.
	Fits map[Combination]Fit
}

// SuggestionGroup is a resource group the project can use.
type SuggestionGroup struct {
	ID   entity.ResourceGroupID
	Name string
	// Default is true for the default resource group of the project.
	Default bool
	// Devices lists each device model of the group once.
	Devices []SuggestionDevice
	// Refused are the names of the configurations the group does not take. Their combinations
	// are neither suggested nor excluded.
	Refused []string
}

// SuggestionDevice is a GPU device of a resource group.
type SuggestionDevice struct {
	// ModelID is zero for a device without a model.
	ModelID devicemodelentity.DeviceModelID
	Name    string
	// Memory is the memory of one device in bytes.
	Memory int64
}

// SuggestionConfiguration is a run configuration and what holds for it in every group.
type SuggestionConfiguration struct {
	Name      string
	Order     int32
	Condition DeviceCondition
	// DeletedReferences are the paths of the references to deleted entities that are used.
	DeletedReferences []string
	// EmptyInputs are the required inputs without a value.
	EmptyInputs []string
	// UnreadableInputs are the inputs whose default folder the user cannot read or the create
	// cannot mount.
	UnreadableInputs []string
}

// SupportKey names a device support. DeviceModelID is zero for a CPU configuration.
type SupportKey struct {
	Configuration string
	DeviceModelID devicemodelentity.DeviceModelID
}

// Combination is a run configuration on a device of a resource group. DeviceModelID is zero for a
// CPU configuration and for a device without a model.
type Combination struct {
	ResourceGroupID entity.ResourceGroupID
	Configuration   string
	DeviceModelID   devicemodelentity.DeviceModelID
}

// Placement is the result of the schedule computation of all the replicas.
type Placement string

// The placements.
const (
	PlacementNow  Placement = "now"
	PlacementWait Placement = "wait"
	// PlacementOverNode asks for more than all the resources of any one node.
	PlacementOverNode Placement = "over-node"
)

// Limit is the result of the resource limits.
type Limit string

// The limit results.
const (
	LimitWithin Limit = "within"
	// LimitShort asks for more than what is left of a limit.
	LimitShort Limit = "short"
	// LimitOver asks for more than a limit itself.
	LimitOver Limit = "over"
)

// Fit is how a combination fits the free resources and the limits.
type Fit struct {
	Placement Placement
	Limit     Limit
	// ImageUnusable is true when an image of the combination cannot be used. It is of a
	// combination as a resource group may fill in the image.
	ImageUnusable bool
}

// WaitType is why a suggestion does not start now.
type WaitType string

// The waits.
const (
	WaitResources WaitType = "resources"
	WaitLimit     WaitType = "limit"
)

// ExclusionType is why a combination cannot start.
type ExclusionType string

// The exclusions.
const (
	// ExcludedNotNamed is a named configuration on a device it does not name.
	ExcludedNotNamed ExclusionType = "not-named"
	// ExcludedNamedElsewhere is a generic configuration on a device another one names.
	ExcludedNamedElsewhere ExclusionType = "named-elsewhere"
	// ExcludedNoDevice is a configuration no resource group has a device for.
	ExcludedNoDevice         ExclusionType = "no-device"
	ExcludedNoDeviceModel    ExclusionType = "no-device-model"
	ExcludedUnsupported      ExclusionType = "unsupported"
	ExcludedMemory           ExclusionType = "memory"
	ExcludedOverNode         ExclusionType = "over-node"
	ExcludedOverLimit        ExclusionType = "over-limit"
	ExcludedImage            ExclusionType = "image"
	ExcludedDeletedReference ExclusionType = "deleted-reference"
)

// ExclusionReason is one reason and the values it needs.
type ExclusionReason struct {
	Type ExclusionType
	// Text is the reason of an unsupported device, as written.
	Text string
	// MinMemory and Memory are the memory asked for and that of the device, for ExcludedMemory.
	MinMemory int64
	Memory    int64
	// References are the paths, for ExcludedDeletedReference.
	References []string
}

// Suggestion is a combination that can start.
type Suggestion struct {
	Combination
	Verified bool
	// Waits is empty for a suggestion that starts now.
	Waits []WaitType
	// InputsToChoose are the names of the inputs the user chooses before the start.
	InputsToChoose []string
}

// Exclusion is a combination that cannot start. For ExcludedNoDevice it names the configuration
// only.
type Exclusion struct {
	Combination
	Reasons []ExclusionReason
}

// Suggestions are the combinations of a request.
type Suggestions struct {
	// Suggested are in the order of the suggestions.
	Suggested []Suggestion
	Excluded  []Exclusion
}

// position is where a combination sorts among those of the same verification and start.
type position struct {
	order         int32
	otherGroup    bool
	group, device string
	deviceID      devicemodelentity.DeviceModelID
}

func (p position) compare(o position) int {
	x, y := p.deviceID.UUID(), o.deviceID.UUID()
	return cmp.Or(
		cmp.Compare(p.order, o.order),
		compareFirst(!p.otherGroup, !o.otherGroup),
		cmp.Compare(p.group, o.group),
		cmp.Compare(p.device, o.device),
		bytes.Compare(x[:], y[:]),
	)
}

// compareFirst sorts true before false.
func compareFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	default:
		return 1
	}
}

type suggested struct {
	position   position
	suggestion Suggestion
}

type excluded struct {
	position  position
	exclusion Exclusion
}

type suggester struct {
	request   SuggestionRequest
	named     map[devicemodelentity.DeviceModelID]bool
	suggested []suggested
	excluded  []excluded
}

// DeviceExcludes reports whether the device alone excludes the GPU configuration, so that no
// placement of the combination has to be computed.
func (r SuggestionRequest) DeviceExcludes(g SuggestionConfiguration, d SuggestionDevice) (bool, error) {
	minMemory, err := g.minMemory()
	if err != nil {
		return false, err
	}
	return len(newSuggester(r).device(g, d, minMemory)) > 0, nil
}

func newSuggester(request SuggestionRequest) *suggester {
	s := &suggester{request: request, named: map[devicemodelentity.DeviceModelID]bool{}}
	for _, g := range request.Configurations {
		for _, id := range g.Condition.DeviceModelIDs {
			s.named[id] = true
		}
	}
	return s
}

// minMemory is that of a generic condition, zero for another one.
func (g SuggestionConfiguration) minMemory() (int64, error) {
	if g.Condition.Type != ConditionGeneric {
		return 0, nil
	}
	if g.Condition.MinMemory == nil {
		return 0, fmt.Errorf("configuration %s: a generic condition has no minimum memory", g.Name)
	}
	n, err := resourceopts.ParseSize(g.Condition.MinMemory.Expr)
	if err != nil {
		return 0, fmt.Errorf("configuration %s: read the minimum memory: %w", g.Name, err)
	}
	return n, nil
}

// Suggest matches the run configurations to the devices of the groups. The order does not depend
// on that of the request: verified first, then those that start now, the order of the
// configuration, the default group of the project, the group name and the device name.
func Suggest(request SuggestionRequest) (Suggestions, error) {
	s := newSuggester(request)
	for _, g := range request.Configurations {
		if err := s.configuration(g); err != nil {
			return Suggestions{}, err
		}
	}
	return s.sorted(), nil
}

func (s *suggester) configuration(g SuggestionConfiguration) error {
	minMemory, err := g.minMemory()
	if err != nil {
		return err
	}
	hasDevice := false
	for _, group := range s.request.Groups {
		// A refused configuration still counts the devices of the group, so that it is not told as
		// one no resource group has a device for.
		refused := slices.Contains(group.Refused, g.Name)
		if g.Condition.Type == ConditionCPU {
			hasDevice = true
			if refused {
				continue
			}
			if err := s.add(g, group, SuggestionDevice{}, nil); err != nil {
				return err
			}
			continue
		}
		for _, d := range group.Devices {
			named := slices.Contains(g.Condition.DeviceModelIDs, d.ModelID)
			hasDevice = hasDevice || named || g.Condition.Type == ConditionGeneric
			if refused {
				continue
			}
			if err := s.add(g, group, d, s.device(g, d, minMemory)); err != nil {
				return err
			}
		}
	}
	if !hasDevice {
		s.excluded = append(s.excluded, excluded{
			position: position{order: g.Order, otherGroup: true},
			exclusion: Exclusion{
				Combination: Combination{Configuration: g.Name},
				Reasons:     []ExclusionReason{{Type: ExcludedNoDevice}},
			},
		})
	}
	return nil
}

// device returns the reasons the device itself excludes a GPU configuration.
func (s *suggester) device(g SuggestionConfiguration, d SuggestionDevice, minMemory int64) []ExclusionReason {
	if d.ModelID == (devicemodelentity.DeviceModelID{}) {
		return []ExclusionReason{{Type: ExcludedNoDeviceModel}}
	}
	// An unsupported device is told first: its reason holds whatever the condition of the
	// configuration says.
	var out []ExclusionReason
	for _, u := range s.request.Unsupported {
		if u.DeviceModelID == d.ModelID {
			out = append(out, ExclusionReason{Type: ExcludedUnsupported, Text: u.Reason})
		}
	}
	if g.Condition.Type == ConditionNamed && !slices.Contains(g.Condition.DeviceModelIDs, d.ModelID) {
		return append(out, ExclusionReason{Type: ExcludedNotNamed})
	}
	if g.Condition.Type == ConditionGeneric && s.named[d.ModelID] {
		return append(out, ExclusionReason{Type: ExcludedNamedElsewhere})
	}
	if d.Memory < minMemory {
		out = append(out, ExclusionReason{Type: ExcludedMemory, MinMemory: minMemory, Memory: d.Memory})
	}
	return out
}

// matches reports whether the device takes the configuration at all, so that its fit and the
// state of the configuration are worth telling.
func matches(reasons []ExclusionReason) bool {
	return !slices.ContainsFunc(reasons, func(r ExclusionReason) bool {
		return r.Type == ExcludedNoDeviceModel || r.Type == ExcludedNotNamed || r.Type == ExcludedNamedElsewhere
	})
}

// fitted is what the fit of a combination tells.
type fitted struct {
	reasons []ExclusionReason
	waits   []WaitType
}

// fit returns the reasons and the waits of a configuration that matches the device. A
// combination that is not excluded yet has to have a fit.
func (s *suggester) fit(g SuggestionConfiguration, key Combination, excluded bool) (fitted, error) {
	var reasons []ExclusionReason
	var waits []WaitType
	fit, ok := s.request.Fits[key]
	broken := fit.ImageUnusable || fit.Limit == LimitOver || len(g.DeletedReferences) > 0
	if (!ok || fit.Placement == "" || fit.Limit == "") && !broken && !excluded {
		return fitted{}, fmt.Errorf("configuration %s: a combination has no fit", g.Name)
	}
	switch fit.Placement {
	case PlacementNow:
	case PlacementOverNode:
		reasons = append(reasons, ExclusionReason{Type: ExcludedOverNode})
	case PlacementWait:
		waits = append(waits, WaitResources)
	}
	switch fit.Limit {
	case LimitWithin:
	case LimitOver:
		reasons = append(reasons, ExclusionReason{Type: ExcludedOverLimit})
	case LimitShort:
		waits = append(waits, WaitLimit)
	}
	if fit.ImageUnusable {
		reasons = append(reasons, ExclusionReason{Type: ExcludedImage})
	}
	if len(g.DeletedReferences) > 0 {
		refs := slices.Sorted(slices.Values(g.DeletedReferences))
		reasons = append(reasons, ExclusionReason{Type: ExcludedDeletedReference, References: refs})
	}
	return fitted{reasons: reasons, waits: waits}, nil
}

func (s *suggester) add(g SuggestionConfiguration, group SuggestionGroup, d SuggestionDevice, reasons []ExclusionReason) error {
	key := Combination{ResourceGroupID: group.ID, Configuration: g.Name, DeviceModelID: d.ModelID}
	at := position{order: g.Order, otherGroup: !group.Default, group: group.Name, device: d.Name, deviceID: d.ModelID}
	var waits []WaitType
	if matches(reasons) {
		f, err := s.fit(g, key, len(reasons) > 0)
		if err != nil {
			return err
		}
		reasons, waits = append(reasons, f.reasons...), f.waits
	}
	if len(reasons) > 0 {
		s.excluded = append(s.excluded, excluded{position: at, exclusion: Exclusion{Combination: key, Reasons: reasons}})
		return nil
	}
	inputs := slices.Concat(g.EmptyInputs, g.UnreadableInputs)
	slices.Sort(inputs)
	s.suggested = append(s.suggested, suggested{position: at, suggestion: Suggestion{
		Combination:    key,
		Verified:       s.request.Verified[SupportKey{Configuration: g.Name, DeviceModelID: d.ModelID}],
		Waits:          waits,
		InputsToChoose: slices.Compact(inputs),
	}})
	return nil
}

func (s *suggester) sorted() Suggestions {
	slices.SortFunc(s.suggested, func(a, b suggested) int {
		return cmp.Or(
			compareFirst(a.suggestion.Verified, b.suggestion.Verified),
			compareFirst(len(a.suggestion.Waits) == 0, len(b.suggestion.Waits) == 0),
			a.position.compare(b.position),
		)
	})
	slices.SortFunc(s.excluded, func(a, b excluded) int { return a.position.compare(b.position) })
	var out Suggestions
	for _, v := range s.suggested {
		out.Suggested = append(out.Suggested, v.suggestion)
	}
	for _, v := range s.excluded {
		out.Excluded = append(out.Excluded, v.exclusion)
	}
	return out
}
