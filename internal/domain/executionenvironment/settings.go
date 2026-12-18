package executionenvironment

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// GPUSlot is the resource slot whose requests the DeviceClasses of an environment map to a
// DeviceClass. It is the only key of GPUDeviceClasses.
const GPUSlot = "cuda.mem"

// MaxSubdomainLength is the length limit of a DNS subdomain: a driver name, a DeviceClass name,
// a ServiceAccount name and a cluster domain.
const MaxSubdomainLength = 253

// MaxImageLength is the length limit of the entrypoint image reference.
const MaxImageLength = 1024

// MaxPVCPrefixLength is the length limit of the prefix of a PVC name. The name of a PVC is a DNS
// subdomain, and the id of a volume follows the prefix.
const MaxPVCPrefixLength = 200

// MaxDeviceEntries is the number of entries a device class map or a device attribute map holds at most.
const MaxDeviceEntries = 64

// MaxDeviceValueLength is the length limit of a device name, a DeviceClass and an attribute value.
const MaxDeviceValueLength = 253

// Settings are the GPU and Pod settings of the Kubernetes runtime of an environment. A nil field
// is the default of the runtime. A fake environment does not read them.
type Settings struct {
	// GPUDriver is the DRA driver whose ResourceSlices give the GPU capacity of a node.
	GPUDriver *string
	// GPUDeviceClass is the DeviceClass of the GPU slot when GPUDeviceClasses is nil.
	GPUDeviceClass *string
	// GPUMemoryCapacity is the capacity of a device that holds its memory: a name of the driver or `domain/name`.
	GPUMemoryCapacity *string
	// GPUDeviceClasses maps the GPU slot (GPUSlot) to the DeviceClass of its ResourceClaim.
	GPUDeviceClasses map[string]string
	// GPUDeviceAttributes are the string attributes a device has to have to be a GPU.
	GPUDeviceAttributes map[string]string
	// EntrypointImage is the image whose initContainer copies the kernel entrypoint.
	EntrypointImage *string
	// KernelServiceAccount is the ServiceAccount of a kernel Pod.
	KernelServiceAccount *string
	// VolumePVCPrefix is put before the id of a volume in the name of its PVC.
	VolumePVCPrefix *string
	// ClusterDomain is the DNS domain of the cluster.
	ClusterDomain *string
	// DisablePodGroups is for a cluster without the PodGroup API: it accepts only single-kernel sessions.
	DisablePodGroups bool
}

// SettingsUpdate is the update of Settings. A field left out stays; null clears a field to the
// default of the runtime. DisablePodGroups is not cleared: it is a flag.
type SettingsUpdate struct {
	GPUDriver            patch.Value[string]
	GPUDeviceClass       patch.Value[string]
	GPUMemoryCapacity    patch.Value[string]
	GPUDeviceClasses     patch.Value[map[string]string]
	GPUDeviceAttributes  patch.Value[map[string]string]
	EntrypointImage      patch.Value[string]
	KernelServiceAccount patch.Value[string]
	VolumePVCPrefix      patch.Value[string]
	ClusterDomain        patch.Value[string]
	DisablePodGroups     *bool
}

// IsEmpty reports whether the update changes nothing.
func (u SettingsUpdate) IsEmpty() bool {
	return u.GPUDriver.IsOmitted() && u.GPUDeviceClass.IsOmitted() && u.GPUMemoryCapacity.IsOmitted() &&
		u.GPUDeviceClasses.IsOmitted() && u.GPUDeviceAttributes.IsOmitted() && u.EntrypointImage.IsOmitted() &&
		u.KernelServiceAccount.IsOmitted() && u.VolumePVCPrefix.IsOmitted() && u.ClusterDomain.IsOmitted() &&
		u.DisablePodGroups == nil
}

// check checks the values the update sets.
func (u SettingsUpdate) check(op errcode.Operation) error {
	var s Settings
	s.GPUDriver = setValue(u.GPUDriver)
	s.GPUDeviceClass = setValue(u.GPUDeviceClass)
	s.GPUMemoryCapacity = setValue(u.GPUMemoryCapacity)
	s.EntrypointImage = setValue(u.EntrypointImage)
	s.KernelServiceAccount = setValue(u.KernelServiceAccount)
	s.VolumePVCPrefix = setValue(u.VolumePVCPrefix)
	s.ClusterDomain = setValue(u.ClusterDomain)
	if m, ok := u.GPUDeviceClasses.Get(); ok {
		s.GPUDeviceClasses = nonNil(m)
	}
	if m, ok := u.GPUDeviceAttributes.Get(); ok {
		s.GPUDeviceAttributes = nonNil(m)
	}
	return s.check(op)
}

func setValue(v patch.Value[string]) *string {
	s, ok := v.Get()
	if !ok {
		return nil
	}
	return &s
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// check checks the values of the settings by the rules of the Kubernetes runtime: a driver, a
// DeviceClass, a ServiceAccount and a cluster domain are DNS subdomains, the capacity and the
// attributes of a device are a name or `domain/name`, and the only slot of the DeviceClasses is
// the GPU slot.
func (s Settings) check(op errcode.Operation) error {
	for _, f := range []struct {
		name string
		v    *string
	}{
		{"gpu_driver", s.GPUDriver},
		{"gpu_device_class", s.GPUDeviceClass},
		{"kernel_service_account", s.KernelServiceAccount},
		{"cluster_domain", s.ClusterDomain},
	} {
		if f.v == nil {
			continue
		}
		if err := checkSubdomain(op, f.name, *f.v); err != nil {
			return err
		}
	}
	if s.GPUMemoryCapacity != nil {
		if err := checkDeviceName(op, "gpu_memory_capacity", *s.GPUMemoryCapacity); err != nil {
			return err
		}
	}
	if err := s.checkMaps(op); err != nil {
		return err
	}
	if s.EntrypointImage != nil {
		if n := len(*s.EntrypointImage); n < 1 || n > MaxImageLength || strings.ContainsAny(*s.EntrypointImage, " \t\r\n") {
			return invalid(op, fmt.Sprintf("entrypoint_image is an image reference of 1 to %d characters without a space", MaxImageLength))
		}
	}
	if p := s.VolumePVCPrefix; p != nil && !isPVCPrefix(*p) {
		return invalid(op, fmt.Sprintf("volume_pvc_prefix is 1 to %d lower case letters, digits, hyphens and dots, starting with a letter or a digit", MaxPVCPrefixLength))
	}
	return nil
}

func (s Settings) checkMaps(op errcode.Operation) error {
	if len(s.GPUDeviceClasses) > MaxDeviceEntries || len(s.GPUDeviceAttributes) > MaxDeviceEntries {
		return invalid(op, fmt.Sprintf("a device map has at most %d entries", MaxDeviceEntries))
	}
	for slot, class := range s.GPUDeviceClasses {
		if slot != GPUSlot {
			return invalid(op, fmt.Sprintf("gpu_device_classes has the slot %q, the only slot is %q", slot, GPUSlot))
		}
		if class == "" || len(class) > MaxDeviceValueLength {
			return invalid(op, fmt.Sprintf("the DeviceClass of the slot %q has 1 to %d characters", slot, MaxDeviceValueLength))
		}
	}
	for name, value := range s.GPUDeviceAttributes {
		if err := checkDeviceName(op, "gpu_device_attributes", name); err != nil {
			return err
		}
		if len(value) > MaxDeviceValueLength {
			return invalid(op, fmt.Sprintf("the value of the device attribute %q is over %d characters", name, MaxDeviceValueLength))
		}
	}
	return nil
}

// checkDeviceName checks a device name: a name of the driver, or `domain/name`.
func checkDeviceName(op errcode.Operation, field, v string) error {
	domain, short, qualified := strings.Cut(v, "/")
	if !qualified {
		domain, short = "driver", v
	}
	if domain == "" || short == "" || strings.Contains(short, "/") || len(v) > MaxDeviceValueLength {
		return invalid(op, fmt.Sprintf("%s has the device name %q, which is not a name or domain/name of at most %d characters", field, v, MaxDeviceValueLength))
	}
	return nil
}

// checkSubdomain checks a DNS subdomain: labels of lower case letters, digits and hyphens joined
// by dots, 253 characters at most.
func checkSubdomain(op errcode.Operation, field, v string) error {
	ok := len(v) >= 1 && len(v) <= MaxSubdomainLength
	for _, label := range strings.Split(v, ".") {
		ok = ok && isLabel(label)
	}
	if !ok {
		return invalid(op, fmt.Sprintf("%s must be a DNS subdomain of at most %d characters: labels of lower case letters, digits and hyphens joined by dots", field, MaxSubdomainLength))
	}
	return nil
}

// isLabel reports whether v is a DNS label.
func isLabel(v string) bool {
	if n := len(v); n < 1 || n > MaxNameLength {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		edge := i == 0 || i == len(v)-1
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-' && !edge:
		default:
			return false
		}
	}
	return true
}

// isPVCPrefix reports whether v can start the name of a PVC: lower case letters, digits, hyphens
// and dots, starting with a letter or a digit.
func isPVCPrefix(v string) bool {
	if n := len(v); n < 1 || n > MaxPVCPrefixLength {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case (c == '-' || c == '.') && i > 0:
		default:
			return false
		}
	}
	return true
}

// DecodeStringMap reads a jsonb object of strings: nil for NULL.
func DecodeStringMap(raw []byte) (map[string]string, error) {
	if raw == nil {
		return nil, nil
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("read a jsonb object of strings: %w", err)
	}
	if m == nil {
		m = map[string]string{}
	}
	return m, nil
}

// EncodeStringMap writes a map as a jsonb object: nil for NULL.
func EncodeStringMap(m map[string]string) ([]byte, error) {
	if m == nil {
		return nil, nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("write a map of strings as jsonb: %w", err)
	}
	return raw, nil
}

// ParseStringMap reads the JSON an API input holds in a field that is an object of strings. A
// value that is not an object of strings is an invalid input of the operation. The JSON `null`
// is a nil map.
func ParseStringMap(op errcode.Operation, field string, raw []byte) (map[string]string, error) {
	m, err := DecodeStringMap(raw)
	if err != nil {
		return nil, StringMapInvalid(op, field)
	}
	return m, nil
}

// StringMapInvalid is the invalid input of a field that is not an object of strings.
func StringMapInvalid(op errcode.Operation, field string) error {
	return invalid(op, field+" is not an object of strings")
}
