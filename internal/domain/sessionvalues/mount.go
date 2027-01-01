package sessionvalues

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MountInput is a virtual folder a kernel group mounts.
type MountInput struct {
	VFolderID        entity.VFolderID
	Subpath          *string
	MountDestination *string
	Permission       *string
}

// Destination is the mount path inside the container: the given one, or the folder name under
// /home/work once WithDefaultDestination has set it. It is empty before that.
func (m MountInput) Destination() string {
	if m.MountDestination == nil {
		return ""
	}
	return *m.MountDestination
}

// WithDefaultDestination returns the mount with /home/work/<name> as the destination when it
// names none.
func (m MountInput) WithDefaultDestination(name string) MountInput {
	if m.Destination() == "" {
		d := "/home/work/" + name
		m.MountDestination = &d
	}
	return m
}

// CheckMountDestinations rejects two mounts of one destination. A mount with no destination
// is not compared.
func CheckMountDestinations(mounts []MountInput) error {
	dests := make(map[string]struct{}, len(mounts))
	for _, m := range mounts {
		d := m.Destination()
		if d == "" {
			continue
		}
		if _, dup := dests[d]; dup {
			return errcode.NewEntity(entity.SessionKind{}.Type(), errcode.Create, errcode.InvalidInput).
				WithMsg(fmt.Sprintf("mount destination %s is given twice", d))
		}
		dests[d] = struct{}{}
	}
	return nil
}

// SettleMountDestinations gives each mount that names no destination the default one of its
// folder name, in place, and rejects two mounts of one destination.
func SettleMountDestinations(mounts []MountInput, names map[entity.VFolderID]string) error {
	for i := range mounts {
		mounts[i] = mounts[i].WithDefaultDestination(names[mounts[i].VFolderID])
	}
	return CheckMountDestinations(mounts)
}
