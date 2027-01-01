package kubernetes

import (
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/api/validate/content"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

const (
	slotCPU = "cpu"
	slotMem = "mem"
)

// device is an accelerator slot of a kernel: count whole devices when memory is nil, else a share
// of memory bytes of one device.
type device struct {
	slot   string
	class  string
	count  int64
	memory *resource.Quantity
}

// mount is a vfolder mount of a kernel: a subPath of the PVC of its volume. root is the subPath of
// the root of the vfolder, and userDir the one of the directory of the session owner in it, empty
// for a session with no owner.
type mount struct {
	pvc      string
	root     string
	userDir  string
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
	// previous makes the spec as the version before the inputs of the kernel entrypoint did.
	previous bool
	// delayedCheck makes the spec as the version that delayed the first health check did.
	delayedCheck bool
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

// withKindsOf returns the plan with the kind of each mount as cur has it, and whether that changes
// a mount. The kind of cur is read from the subPath of the mount of the same destination, when that
// is the root of the vfolder or the user directory of the plan.
func (p plan) withKindsOf(cur corev1.PodSpec) (plan, bool) {
	had := map[string]string{}
	for _, c := range cur.Containers {
		for _, m := range c.VolumeMounts {
			had[m.MountPath] = m.SubPath
		}
	}
	changed := false
	p.mounts = slices.Clone(p.mounts)
	for i := range p.mounts {
		m := &p.mounts[i]
		if sub := had[m.dest]; sub != m.subPath && sub != "" && (sub == m.root || sub == m.userDir) {
			m.subPath, changed = sub, true
		}
	}
	return p, changed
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
		p.addShmem(*req.Shmem)
	}
	if err := checkEnvironNames(req.Environ); err != nil {
		return plan{}, err
	}
	for _, m := range req.Mounts {
		mt, err := r.resolveMount(m, req.OwnerID)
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

// addShmem adds the shared memory, which the memory of the container holds too.
func (p *plan) addShmem(bytes int64) {
	p.shmem = resource.NewQuantity(bytes, resource.BinarySI)
	if p.mem != nil {
		p.mem = resource.NewQuantity(p.mem.Value()+bytes, resource.BinarySI)
	}
}

// checkEnvironNames rejects a user environ with a name that may not be set.
func checkEnvironNames(environ map[string]string) error {
	for k := range environ {
		if why := resourceopts.EnvironNameRefusal(k); why != "" {
			return rejected(CodeInvalid, why)
		}
	}
	return nil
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

func (r *Runtime) resolveMount(m session.KernelMount, owner *entity.UserID) (mount, error) {
	bad := func(msg string) error {
		return rejected(CodeBadMount, "the mount of vfolder "+m.VFolderID.String()+": "+msg)
	}
	switch {
	case m.VolumeID == nil:
		return mount{}, bad("the vfolder is on no managed volume")
	case m.Subpath != "":
		return mount{}, bad("a subpath set by the user is not supported")
	case m.Kind == session.MountUserDirectory && owner == nil:
		return mount{}, bad("the session has no owner for the user directory")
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
	out := mount{pvc: r.opts.VolumePVCPrefix + m.VolumeID.String(), root: clean, subPath: clean, dest: m.Destination, readOnly: perm == "ro"}
	if owner != nil {
		out.userDir = storageproxy.UserDirectoryPath(clean, owner.UUID())
	}
	if m.Kind == session.MountUserDirectory {
		out.subPath = out.userDir
	}
	return out, nil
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
