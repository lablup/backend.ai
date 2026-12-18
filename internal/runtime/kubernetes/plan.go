package kubernetes

import (
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/api/validate/content"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/lablup/backend.ai/internal/domain/session"
)

const (
	// maxEnvKeyLen is the longest key a Secret holds.
	maxEnvKeyLen = 253
	slotCPU      = "cpu"
	slotMem      = "mem"
)

// device is an accelerator slot of a kernel: count whole devices when memory is nil, else a share
// of memory bytes of one device.
type device struct {
	slot   string
	class  string
	count  int64
	memory *resource.Quantity
}

// mount is a vfolder mount of a kernel: a subPath of the PVC of its volume.
type mount struct {
	pvc      string
	subPath  string
	dest     string
	readOnly bool
}

// plan is what a kernel request means for the cluster, checked.
type plan struct {
	cpu, mem *resource.Quantity
	shmem    *resource.Quantity
	devices  []device
	mounts   []mount
	gang     bool
}

// pvcs returns the PVC names of the mounts, each once.
func (p plan) pvcs() []string {
	var out []string
	for _, m := range p.mounts {
		if !slices.Contains(out, m.pvc) {
			out = append(out, m.pvc)
		}
	}
	return out
}

// environKey is a key a Secret may hold, and a name an environment variable may have.
func environKey(k string) bool {
	return len(k) <= maxEnvKeyLen && len(validation.IsEnvVarName(k)) == 0
}

// resolve checks the request and returns its plan, or the rejection.
func (r *Runtime) resolve(req session.KernelRequest) (plan, error) {
	var p plan
	for _, s := range req.Resources {
		if err := r.addSlot(&p, s, req.CudaDevices); err != nil {
			return plan{}, err
		}
	}
	if req.Shmem != nil {
		p.shmem = resource.NewQuantity(*req.Shmem, resource.BinarySI)
		if p.mem != nil {
			p.mem = resource.NewQuantity(p.mem.Value()+*req.Shmem, resource.BinarySI)
		}
	}
	for k := range req.Environ {
		if k == bootstrapKey {
			return plan{}, rejected(CodeInvalid, "the environ key "+strconv.Quote(k)+" is reserved for the bootstrap script")
		}
		if !environKey(k) {
			return plan{}, rejected(CodeInvalid, "the environ key "+strconv.Quote(k)+" is not a valid name")
		}
	}
	for _, m := range req.Mounts {
		mt, err := r.resolveMount(m)
		if err != nil {
			return plan{}, err
		}
		p.mounts = append(p.mounts, mt)
	}
	if req.ClusterSize > 1 {
		if r.opts.DisablePodGroups {
			return plan{}, rejected(CodeNoPodGroupAPI, "the cluster has no PodGroup API, so it runs only a session of one kernel")
		}
		p.gang = true
	}
	return p, nil
}

// addSlot adds the slot of a request to the plan. The slot of an accelerator holds the memory of
// a share of one device, or, for a request of whole devices (devices above 0), takes the devices
// and leaves the memory to them.
func (r *Runtime) addSlot(p *plan, s session.Slot, devices int32) error {
	switch class, isDevice := r.opts.DeviceClasses[s.SlotName]; {
	case s.SlotName == slotCPU || s.SlotName == slotMem:
		q, err := resource.ParseQuantity(s.Quantity)
		if err != nil || q.Sign() < 0 {
			return rejected(CodeBadResource, "the quantity "+strconv.Quote(s.Quantity)+" of the slot "+s.SlotName+" is not valid")
		}
		if s.SlotName == slotCPU {
			p.cpu = &q
		} else {
			p.mem = &q
		}
	case isDevice:
		q, err := resource.ParseQuantity(s.Quantity)
		if err != nil || q.Sign() < 0 {
			return rejected(CodeBadResource, "the quantity "+strconv.Quote(s.Quantity)+" of the slot "+s.SlotName+" is not valid")
		}
		switch {
		case devices > 0:
			p.devices = append(p.devices, device{slot: s.SlotName, class: class, count: int64(devices)})
		case q.Sign() > 0:
			p.devices = append(p.devices, device{slot: s.SlotName, class: class, count: 1, memory: &q})
		}
	default:
		return rejected(CodeBadResource, "the kubernetes runtime has no resource for the slot "+s.SlotName)
	}
	return nil
}

func (r *Runtime) resolveMount(m session.KernelMount) (mount, error) {
	bad := func(msg string) error {
		return rejected(CodeBadMount, "the mount of vfolder "+m.VFolderID.String()+": "+msg)
	}
	switch {
	case m.VolumeID == nil:
		return mount{}, bad("the vfolder is on no managed volume")
	case m.Subpath != "":
		return mount{}, bad("a subpath set by the user is not supported")
	case m.VolumePath == "":
		return mount{}, bad("the path of the vfolder in the volume is not recorded")
	case !strings.HasPrefix(m.Destination, "/"):
		return mount{}, bad("the destination " + strconv.Quote(m.Destination) + " is not an absolute path")
	}
	clean := path.Clean(strings.TrimPrefix(m.VolumePath, "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return mount{}, bad("the path " + strconv.Quote(m.VolumePath) + " is not inside the volume")
	}
	perm := m.Permission
	if perm == "" {
		perm = session.DefaultMountPermission
	}
	return mount{pvc: r.opts.VolumePVCPrefix + m.VolumeID.String(), subPath: clean, dest: m.Destination, readOnly: perm == "ro"}, nil
}

// labelValue returns v when it is a valid label value.
func labelValue(v string) (string, bool) {
	return v, v != "" && len(content.IsLabelValue(v)) == 0
}

// kubeArch is the name of an architecture in kubernetes.io/arch.
func kubeArch(a string) string {
	switch a {
	case "x86_64":
		return "amd64"
	case "aarch64":
		return "arm64"
	case "x86":
		return "386"
	}
	return a
}

// BackendArch is the name of a kubernetes.io/arch architecture in Backend.AI (images, agents).
func BackendArch(a string) string {
	switch a {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	case "386":
		return "x86"
	}
	return a
}

func joinInts(v []int32) string {
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.Itoa(int(n))
	}
	return strings.Join(parts, ",")
}

func intText(p *int32) string {
	if p == nil {
		return ""
	}
	return fmt.Sprint(*p)
}
