package recipe

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// maxConfigurations is the number of run configurations of a revision at most.
const maxConfigurations = 20

// The GPU slots and the most whole devices of one kernel, as session.SlotCudaMem,
// session.SlotCudaShares, session.SlotCudaDevice and session.MaxCudaDevices.
const (
	slotCudaMem    = "cuda.mem"
	slotCudaShares = "cuda.shares"
	slotCudaDevice = "cuda.device"
	maxCudaDevices = 64
)

// ConditionType is the form of a device condition.
type ConditionType string

// The device conditions.
const (
	// ConditionNamed names the device models.
	ConditionNamed ConditionType = "named"
	// ConditionGeneric takes any device with at least the memory.
	ConditionGeneric ConditionType = "generic"
	// ConditionCPU asks for no GPU.
	ConditionCPU ConditionType = "cpu"
)

// DeviceCondition is the devices a run configuration is for.
type DeviceCondition struct {
	Type ConditionType `json:"type"`
	// MinMemory is the memory of one device at least, for a generic condition.
	MinMemory *Size `json:"minMemory,omitzero"`
	// DeviceModelIDs are the models of a named condition. The store keeps them apart.
	DeviceModelIDs []devicemodelentity.DeviceModelID `json:"-"`
}

// Equal reports whether two checked conditions say the same.
func (d DeviceCondition) Equal(o DeviceCondition) bool {
	sameMemory := d.MinMemory == o.MinMemory ||
		(d.MinMemory != nil && o.MinMemory != nil && *d.MinMemory == *o.MinMemory)
	return d.Type == o.Type && sameMemory && slices.Equal(
		slices.SortedFunc(slices.Values(d.DeviceModelIDs), compareDeviceModels),
		slices.SortedFunc(slices.Values(o.DeviceModelIDs), compareDeviceModels))
}

func compareDeviceModels(a, b devicemodelentity.DeviceModelID) int {
	x, y := a.UUID(), b.UUID()
	return bytes.Compare(x[:], y[:])
}

// Configuration is a run configuration of a revision.
type Configuration struct {
	Name  string
	Order int32
	// Settings overrides the common settings. Check makes a nil one empty settings.
	Settings  Settings
	Condition DeviceCondition
}

// UnsupportedDevice is a device model a revision does not run on.
type UnsupportedDevice struct {
	DeviceModelID devicemodelentity.DeviceModelID
	Reason        string
}

// RequiredSlotRefusal is why a run of the recipe asks a required slot as 0, after where it is
// written, empty when none does. Each configuration is judged by its settings laid over the common
// ones, and a recipe without one by the common ones. A slot they leave out is not judged: the
// request or a session profile gives it.
func RequiredSlotRefusal(required []string, common Settings, configurations []Configuration) (string, error) {
	if len(configurations) == 0 {
		if why := settingsSlotRefusal(required, common); why != "" {
			return "common: " + why, nil
		}
	}
	m := merger{in: MergeInput{Common: common}}
	for _, c := range configurations {
		layers, err := m.layers(common, c.Settings)
		if err != nil {
			return "", err
		}
		merged, err := mergeLayers(layers)
		if err != nil {
			return "", err
		}
		settings := emptySettings(common)
		if err := json.Unmarshal(merged.tree.raw(), settings); err != nil {
			return "", invalid(err.Error())
		}
		if why := settingsSlotRefusal(required, settings); why != "" {
			return "configurations." + c.Name + ": " + why, nil
		}
	}
	return "", nil
}

func settingsSlotRefusal(required []string, s Settings) string {
	for _, list := range s.resources() {
		slots := make([]resourceopts.Slot, len(list))
		for i, v := range list {
			slots[i] = resourceopts.Slot{SlotName: v.SlotName, Quantity: v.Quantity}
		}
		if why := resourceopts.RequiredSlotRefusal(required, slots, 0); why != "" {
			return why
		}
	}
	return ""
}

// DeploymentSlotRefusal is why a recipe of a deployment or a model deployment does not take the
// slots of the settings, empty when it takes them and for a session. A revision stores its slots
// as written, so cuda.shares and cuda.device, which a session create turns into cuda.mem, are
// rejected whatever their quantity, also where an installation upgraded from main still has such
// a slot type.
func DeploymentSlotRefusal(s Settings) string {
	if _, session := s.(*SessionSettings); session {
		return ""
	}
	for _, slots := range s.resources() {
		for _, v := range slots {
			if v.SlotName == slotCudaShares || v.SlotName == slotCudaDevice {
				return "a deployment takes no " + v.SlotName + ": write the GPU as " + slotCudaMem
			}
		}
	}
	return ""
}

func (c *checker) deploymentSlots(s Settings) {
	why := DeploymentSlotRefusal(s)
	c.require(why == "", why)
}

func emptySettings(common Settings) Settings {
	switch common.(type) {
	case *SessionSettings:
		return &SessionSettings{}
	case *DeploymentSettings:
		return &DeploymentSettings{}
	default:
		return &ModelDeploymentSettings{}
	}
}

func sameKind(a, b Settings) bool {
	return fmt.Sprintf("%T", a) == fmt.Sprintf("%T", b)
}

func (c *checker) configurations(configurations []Configuration, common Settings) {
	c.require(len(configurations) >= 1 && len(configurations) <= maxConfigurations,
		fmt.Sprintf("a recipe has 1 to %d run configurations", maxConfigurations))
	for i := range configurations {
		g := &configurations[i]
		c.path = "configurations." + g.Name + ": "
		c.name(g.Name)
		c.require(!slices.ContainsFunc(configurations[:i], func(o Configuration) bool { return o.Name == g.Name }),
			"the name is given twice")
		c.require(!slices.ContainsFunc(configurations[:i], func(o Configuration) bool { return o.Order == g.Order }),
			fmt.Sprintf("order %d is given twice", g.Order))
		if g.Settings == nil {
			g.Settings = emptySettings(common)
		}
		if !sameKind(g.Settings, common) {
			c.require(false, "the settings are of another kind of recipe")
			continue
		}
		g.Settings.normalize(c)
		c.deploymentSlots(g.Settings)
		model, ok := g.Settings.(*ModelDeploymentSettings)
		c.require(!ok || model.InitialRevision == nil || model.InitialRevision.RuntimeVariantID == nil,
			"the runtime variant is written in the common settings only")
		session, ok := common.(*SessionSettings)
		override, _ := g.Settings.(*SessionSettings)
		c.require(!ok || session.KernelGroups == nil || override.KernelGroups != nil ||
			(override.ClusterSize == nil && override.Resources == nil && override.ImageID == nil),
			"the common settings have kernelGroups: write kernelGroups, not clusterSize, imageId or resources")
		c.condition(&g.Condition)
		c.gpuRequest(g, common)
	}
}

func (c *checker) condition(d *DeviceCondition) {
	switch d.Type {
	case ConditionNamed:
		c.require(len(d.DeviceModelIDs) > 0, "a named condition names a device model")
		c.require(d.MinMemory == nil, "a named condition has no minimum memory")
		slices.SortFunc(d.DeviceModelIDs, compareDeviceModels)
		c.require(!slices.ContainsFunc(d.DeviceModelIDs, func(id devicemodelentity.DeviceModelID) bool {
			return id.UUID() == uuid.Nil
		}), "a named condition names no empty device model")
		c.require(len(slices.Compact(slices.Clone(d.DeviceModelIDs))) == len(d.DeviceModelIDs),
			"a device model is named twice")
	case ConditionGeneric:
		c.require(d.DeviceModelIDs == nil, "a generic condition names no device model")
		c.minMemory(d)
	case ConditionCPU:
		c.require(d.DeviceModelIDs == nil && d.MinMemory == nil, "a CPU condition takes no device")
	default:
		c.require(false, fmt.Sprintf("%q is not a device condition", string(d.Type)))
	}
}

func (c *checker) minMemory(d *DeviceCondition) {
	if d.MinMemory == nil {
		c.require(false, "a generic condition has a minimum memory")
		return
	}
	n, err := resourceopts.ParseSize(d.MinMemory.Expr)
	c.require(err == nil, "the minimum memory is a positive size")
	d.MinMemory = &Size{Expr: strconv.FormatInt(n, 10)}
}

// gpu checks the GPU slots of the resource lists as session.ConvertGPUSlots does, and reports
// whether one of them asks for a GPU. The quantities are decimals in the short form.
func (c *checker) gpu(lists [][]Slot) bool {
	asks := false
	for _, slots := range lists {
		asked := 0
		for _, s := range slots {
			if s.SlotName != slotCudaMem && s.SlotName != slotCudaShares && s.SlotName != slotCudaDevice {
				continue
			}
			whole := !strings.Contains(s.Quantity, ".")
			c.require(s.SlotName != slotCudaMem || whole, slotCudaMem+" is a whole number of bytes")
			if s.Quantity == "0" {
				continue
			}
			asked++
			if s.SlotName == slotCudaDevice {
				n, err := strconv.Atoi(s.Quantity)
				c.require(err == nil && n <= maxCudaDevices,
					fmt.Sprintf("%s is a whole number of devices of at most %d", slotCudaDevice, maxCudaDevices))
			}
		}
		c.require(asked <= 1, fmt.Sprintf("%s, %s and %s cannot be combined in one request",
			slotCudaMem, slotCudaShares, slotCudaDevice))
		asks = asks || asked > 0
	}
	return asks
}

// gpuRequest checks that the condition fits the resources of the configuration: those it
// writes, else those of the common settings.
func (c *checker) gpuRequest(g *Configuration, common Settings) {
	lists := g.Settings.resources()
	if lists == nil {
		lists = common.resources()
	}
	asks := c.gpu(lists)
	if g.Condition.Type == ConditionCPU {
		c.require(!asks, "a CPU configuration requests no GPU")
	} else {
		c.require(asks, "a configuration for a GPU requests one")
	}
}

func (s *SessionSettings) resources() [][]Slot {
	if s.KernelGroups != nil {
		out := make([][]Slot, len(s.KernelGroups))
		for i, g := range s.KernelGroups {
			out[i] = g.Resources
		}
		return out
	}
	if s.Resources != nil {
		return [][]Slot{s.Resources}
	}
	return nil
}

func (s *DeploymentSettings) resources() [][]Slot {
	if s.InitialRevision == nil || s.InitialRevision.ResourceSlots == nil {
		return nil
	}
	return [][]Slot{s.InitialRevision.ResourceSlots}
}

func (s *ModelDeploymentSettings) resources() [][]Slot {
	if s.InitialRevision == nil || s.InitialRevision.ResourceSlots == nil {
		return nil
	}
	return [][]Slot{s.InitialRevision.ResourceSlots}
}
