package executionenvironment

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxSubdomainLength is the length limit of a DNS subdomain: a driver name, a DeviceClass name,
// a ServiceAccount name and a cluster domain.
const MaxSubdomainLength = 253

// MaxNamespaceLength is the length limit of a namespace name, a DNS label.
const MaxNamespaceLength = 63

// MaxDeviceEntries is the number of entries the device attribute map holds at most.
const MaxDeviceEntries = 64

// The limits of the device names and the values by the kube API (`k8s.io/api/resource/v1`
// DriverNameMaxLength, DeviceMaxDomainLength, DeviceMaxIDLength and DeviceAttributeMaxValueLength).
const (
	// MaxDriverLength is the length limit of a driver name.
	MaxDriverLength = 63
	// MaxDeviceDomainLength is the length limit of the domain of a device name.
	MaxDeviceDomainLength = 63
	// MaxQualifiedNameLength is the length limit of the name part of a device name.
	MaxQualifiedNameLength = 32
	// MaxDeviceValueLength is the length limit of an attribute value.
	MaxDeviceValueLength = 64
)

// volumeIDLength is the length of the id of a volume, which follows the prefix in a PVC name.
const volumeIDLength = 36

// Settings are the GPU and Pod settings of the Kubernetes runtime of an environment. A nil field
// is the default of the runtime. A fake environment does not read them.
type Settings struct {
	// GPUDriver is the DRA driver whose ResourceSlices give the GPU capacity of a node.
	GPUDriver *string
	// GPUDeviceClass is the DeviceClass of the GPU slot.
	GPUDeviceClass *string
	// GPUMemoryCapacity is the capacity of a device that holds its memory: a name of the driver or `domain/name`.
	GPUMemoryCapacity *string
	// GPUModelAttribute, GPUGenerationAttribute and GPUUUIDAttribute are the attributes of a device
	// that hold its model name, generation and UUID: names of the driver or `domain/name`.
	GPUModelAttribute      *string
	GPUGenerationAttribute *string
	GPUUUIDAttribute       *string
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
	// NetworkIsolation isolates the kernel Pods with NetworkPolicy: a kernel Pod accepts the
	// connections of its network (and of its project), of Envoy Gateway and of the metrics Collector only. False is for a
	// cluster whose CNI does not enforce NetworkPolicy; the runtime then makes no policy and
	// deletes the ones it made.
	NetworkIsolation bool
	// GatewayNamespace is the namespace of the Pods of Envoy Gateway, which may connect to a
	// kernel Pod.
	GatewayNamespace *string
}

// SettingsUpdate is the update of Settings. A field left out stays; null clears a field to the
// default of the runtime. DisablePodGroups and NetworkIsolation are not cleared: they are flags.
type SettingsUpdate struct {
	GPUDriver              patch.Value[string]
	GPUDeviceClass         patch.Value[string]
	GPUMemoryCapacity      patch.Value[string]
	GPUModelAttribute      patch.Value[string]
	GPUGenerationAttribute patch.Value[string]
	GPUUUIDAttribute       patch.Value[string]
	GPUDeviceAttributes    patch.Value[map[string]string]
	EntrypointImage        patch.Value[string]
	KernelServiceAccount   patch.Value[string]
	VolumePVCPrefix        patch.Value[string]
	ClusterDomain          patch.Value[string]
	DisablePodGroups       *bool
	NetworkIsolation       *bool
	GatewayNamespace       patch.Value[string]
}

// IsEmpty reports whether the update changes nothing.
func (u SettingsUpdate) IsEmpty() bool {
	return u.GPUDriver.IsOmitted() && u.GPUDeviceClass.IsOmitted() && u.GPUMemoryCapacity.IsOmitted() &&
		u.GPUModelAttribute.IsOmitted() && u.GPUGenerationAttribute.IsOmitted() && u.GPUUUIDAttribute.IsOmitted() &&
		u.GPUDeviceAttributes.IsOmitted() && u.EntrypointImage.IsOmitted() &&
		u.KernelServiceAccount.IsOmitted() && u.VolumePVCPrefix.IsOmitted() && u.ClusterDomain.IsOmitted() &&
		u.DisablePodGroups == nil && u.NetworkIsolation == nil && u.GatewayNamespace.IsOmitted()
}

// check checks the values the update sets.
func (u SettingsUpdate) check(op errcode.Operation) error {
	var s Settings
	s.GPUDriver = setValue(u.GPUDriver)
	s.GPUDeviceClass = setValue(u.GPUDeviceClass)
	s.GPUMemoryCapacity = setValue(u.GPUMemoryCapacity)
	s.GPUModelAttribute = setValue(u.GPUModelAttribute)
	s.GPUGenerationAttribute = setValue(u.GPUGenerationAttribute)
	s.GPUUUIDAttribute = setValue(u.GPUUUIDAttribute)
	s.EntrypointImage = setValue(u.EntrypointImage)
	s.KernelServiceAccount = setValue(u.KernelServiceAccount)
	s.VolumePVCPrefix = setValue(u.VolumePVCPrefix)
	s.ClusterDomain = setValue(u.ClusterDomain)
	s.GatewayNamespace = setValue(u.GatewayNamespace)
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

// check checks the format of the values by the rules of the Kubernetes runtime: a driver, a
// DeviceClass, a ServiceAccount and a cluster domain are DNS subdomains, the capacity and the
// attributes of a device are a qualified name, and a PVC prefix makes a PVC name that is a DNS
// subdomain. The length limits of the strings are in the schemas.
func (s Settings) check(op errcode.Operation) error {
	for _, f := range []struct {
		name string
		v    *string
		max  int
	}{
		{"gpu_driver", s.GPUDriver, MaxDriverLength},
		{"gpu_device_class", s.GPUDeviceClass, MaxSubdomainLength},
		{"kernel_service_account", s.KernelServiceAccount, MaxSubdomainLength},
		{"cluster_domain", s.ClusterDomain, MaxSubdomainLength},
	} {
		if f.v == nil {
			continue
		}
		if err := checkSubdomain(op, f.name, *f.v, f.max); err != nil {
			return err
		}
	}
	if ns := s.GatewayNamespace; ns != nil && (strings.Contains(*ns, ".") || !isSubdomain(*ns, MaxNamespaceLength)) {
		return invalid(op, fmt.Sprintf("gateway_namespace must be a namespace name of at most %d characters: lower case letters, digits and hyphens, starting and ending with a letter or a digit", MaxNamespaceLength))
	}
	for _, f := range []struct {
		name string
		v    *string
	}{
		{"gpu_memory_capacity", s.GPUMemoryCapacity},
		{"gpu_model_attribute", s.GPUModelAttribute},
		{"gpu_generation_attribute", s.GPUGenerationAttribute},
		{"gpu_uuid_attribute", s.GPUUUIDAttribute},
	} {
		if f.v == nil {
			continue
		}
		if err := checkDeviceName(op, f.name, *f.v); err != nil {
			return err
		}
	}
	if err := s.checkMaps(op); err != nil {
		return err
	}
	if s.EntrypointImage != nil && (*s.EntrypointImage == "" || strings.ContainsAny(*s.EntrypointImage, " \t\r\n")) {
		return invalid(op, "entrypoint_image is an image reference without a space")
	}
	if p := s.VolumePVCPrefix; p != nil && !validPVCPrefix(*p) {
		return invalid(op, "volume_pvc_prefix must make the name of a PVC a DNS subdomain: lower case letters, digits, hyphens and dots, starting with a letter or a digit")
	}
	return nil
}

func (s Settings) checkMaps(op errcode.Operation) error {
	if len(s.GPUDeviceAttributes) > MaxDeviceEntries {
		return invalid(op, fmt.Sprintf("gpu_device_attributes has at most %d entries", MaxDeviceEntries))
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

// checkDeviceName checks a device name: a name of the driver, or `domain/name`, where the domain is
// a DNS subdomain of at most 63 characters and the name is a C identifier of at most 32 characters.
func checkDeviceName(op errcode.Operation, field, v string) error {
	domain, short, qualified := strings.Cut(v, "/")
	if !qualified {
		short = v
	}
	if !isIdentifier(short) || qualified && !isSubdomain(domain, MaxDeviceDomainLength) {
		return invalid(op, fmt.Sprintf("%s has the device name %q, which is not a name or subdomain/name: the name is a C identifier of at most %d characters", field, v, MaxQualifiedNameLength))
	}
	return nil
}

// isIdentifier reports whether v is a C identifier of at most MaxQualifiedNameLength characters.
func isIdentifier(v string) bool {
	if n := len(v); n < 1 || n > MaxQualifiedNameLength {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '_':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// checkSubdomain checks a DNS subdomain.
func checkSubdomain(op errcode.Operation, field, v string, max int) error {
	if !isSubdomain(v, max) {
		return invalid(op, fmt.Sprintf("%s must be a DNS subdomain of at most %d characters: labels of lower case letters, digits and hyphens joined by dots", field, max))
	}
	return nil
}

// isSubdomain reports whether v is a DNS subdomain: labels of lower case letters, digits and
// hyphens that start and end with a letter or a digit, joined by dots, max characters at most.
func isSubdomain(v string, max int) bool {
	if n := len(v); n < 1 || n > max {
		return false
	}
	for _, label := range strings.Split(v, ".") {
		if label == "" || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			switch c := label[i]; {
			case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-':
			default:
				return false
			}
		}
	}
	return true
}

// validPVCPrefix reports whether a PVC name made of the prefix and the id of a volume is a DNS
// subdomain.
func validPVCPrefix(v string) bool {
	return v != "" && isSubdomain(v+strings.Repeat("0", volumeIDLength), MaxSubdomainLength)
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
