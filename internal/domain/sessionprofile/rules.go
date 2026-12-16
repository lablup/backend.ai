package sessionprofile

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// The limits of the columns and the inputs.
const (
	MaxNameLength   = 256
	MaxSlotNameSize = 64
	MaxSlots        = 100
	MaxMounts       = 100
	MaxGIDs         = 100
	MaxDelimiters   = 100
	// maxQuantityWholeDigits and quantityScale are the digits of numeric(24,6).
	maxQuantityWholeDigits = 18
	quantityScale          = 6
	minimumColumnValue     = 0
)

// CreateInput is the input of a create. A field left out is null, empty or none.
type CreateInput struct {
	Name                    string
	ContainerUID            *int
	ContainerMainGID        *int
	SupplementaryGIDs       []int
	UseSudo                 *bool
	ClusterMode             *ClusterMode
	InterpolationDelimiters []Delimiter
	Kernel                  KernelInput
}

// KernelInput is the kernel values of a create. A nil Environ is the empty object.
type KernelInput struct {
	ImageID             *uuid.UUID
	SharedMemory        *int64
	Resources           []Slot
	Environ             []byte
	StartupCommand      *string
	BootstrapScript     *string
	BatchTimeoutSeconds *int
	Mounts              []Mount
}

// UpdateInput is the input of an update. A field left out stays. A patch value sent as null
// clears the column. A list that is set replaces the stored list.
type UpdateInput struct {
	Name                    *string
	ContainerUID            patch.Value[int]
	ContainerMainGID        patch.Value[int]
	SupplementaryGIDs       *[]int
	UseSudo                 patch.Value[bool]
	ClusterMode             patch.Value[ClusterMode]
	InterpolationDelimiters patch.Value[[]Delimiter]
	Kernel                  *KernelUpdate
}

// UpdateItem is one profile of a partial bulk update.
type UpdateItem struct {
	ID    entity.SessionProfileID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.SessionProfileID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// KernelUpdate is the kernel values of an update.
type KernelUpdate struct {
	ImageID             patch.Value[uuid.UUID]
	SharedMemory        patch.Value[int64]
	Resources           *[]Slot
	Environ             *[]byte
	StartupCommand      patch.Value[string]
	BootstrapScript     patch.Value[string]
	BatchTimeoutSeconds patch.Value[int]
	Mounts              *[]Mount
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.ContainerUID.IsOmitted() && in.ContainerMainGID.IsOmitted() &&
		in.SupplementaryGIDs == nil && in.UseSudo.IsOmitted() && in.ClusterMode.IsOmitted() &&
		in.InterpolationDelimiters.IsOmitted() && (in.Kernel == nil || in.Kernel.isEmpty())
}

func (k KernelUpdate) isEmpty() bool {
	return k.ImageID.IsOmitted() && k.SharedMemory.IsOmitted() && k.Resources == nil && k.Environ == nil &&
		k.StartupCommand.IsOmitted() && k.BootstrapScript.IsOmitted() && k.BatchTimeoutSeconds.IsOmitted() && k.Mounts == nil
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	op := errcode.Create
	if err := checkName(op, in.Name); err != nil {
		return err
	}
	if err := checkInts(op, in.ContainerUID, in.ContainerMainGID, in.SupplementaryGIDs); err != nil {
		return err
	}
	if in.ClusterMode != nil {
		if err := checkClusterMode(op, *in.ClusterMode); err != nil {
			return err
		}
	}
	if in.InterpolationDelimiters != nil {
		if err := checkDelimiters(op, in.InterpolationDelimiters); err != nil {
			return err
		}
	}
	return in.Kernel.validate(op)
}

func (k KernelInput) validate(op errcode.Operation) error {
	if err := checkKernelValues(op, k.SharedMemory, k.BatchTimeoutSeconds); err != nil {
		return err
	}
	if k.Environ != nil {
		if err := checkEnviron(op, k.Environ); err != nil {
			return err
		}
	}
	if err := checkSlots(op, k.Resources); err != nil {
		return err
	}
	return checkMounts(op, k.Mounts)
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	op := errcode.Update
	if in.Name != nil {
		if err := checkName(op, *in.Name); err != nil {
			return err
		}
	}
	uid, _ := in.ContainerUID.Get()
	gid, _ := in.ContainerMainGID.Get()
	var gids []int
	if in.SupplementaryGIDs != nil {
		gids = *in.SupplementaryGIDs
	}
	if err := checkInts(op, &uid, &gid, gids); err != nil {
		return err
	}
	if m, ok := in.ClusterMode.Get(); ok {
		if err := checkClusterMode(op, m); err != nil {
			return err
		}
	}
	if d, ok := in.InterpolationDelimiters.Get(); ok {
		if err := checkDelimiters(op, d); err != nil {
			return err
		}
	}
	if in.Kernel == nil {
		return nil
	}
	return in.Kernel.validate(op)
}

func (k KernelUpdate) validate(op errcode.Operation) error {
	shm, _ := k.SharedMemory.Get()
	timeout, _ := k.BatchTimeoutSeconds.Get()
	if err := checkKernelValues(op, &shm, &timeout); err != nil {
		return err
	}
	if k.Environ != nil {
		if err := checkEnviron(op, *k.Environ); err != nil {
			return err
		}
	}
	if k.Resources != nil {
		if err := checkSlots(op, *k.Resources); err != nil {
			return err
		}
	}
	if k.Mounts != nil {
		return checkMounts(op, *k.Mounts)
	}
	return nil
}

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, outside 1 to %d", n, MaxNameLength))
	}
	return nil
}

func checkInts(op errcode.Operation, uid, gid *int, gids []int) error {
	switch {
	case uid != nil && *uid < minimumColumnValue:
		return invalid(op, "containerUid must be 0 or more")
	case gid != nil && *gid < minimumColumnValue:
		return invalid(op, "containerMainGid must be 0 or more")
	case len(gids) > MaxGIDs:
		return invalid(op, fmt.Sprintf("%d supplementary gids are given, over the limit %d", len(gids), MaxGIDs))
	case slices.ContainsFunc(gids, func(g int) bool { return g < minimumColumnValue }):
		return invalid(op, "a supplementary gid must be 0 or more")
	}
	return nil
}

func checkClusterMode(op errcode.Operation, m ClusterMode) error {
	if m != SingleNode && m != MultiNode {
		return invalid(op, fmt.Sprintf("%q is not a cluster mode", string(m)))
	}
	return nil
}

func checkDelimiters(op errcode.Operation, ds []Delimiter) error {
	if len(ds) < 1 || len(ds) > MaxDelimiters {
		return invalid(op, fmt.Sprintf("interpolationDelimiters has %d values, outside 1 to %d", len(ds), MaxDelimiters))
	}
	for _, d := range ds {
		if d.Start == "" || d.End == "" {
			return invalid(op, "a delimiter needs a start and an end")
		}
	}
	return nil
}

func checkKernelValues(op errcode.Operation, shm *int64, timeout *int) error {
	switch {
	case shm != nil && *shm < minimumColumnValue:
		return invalid(op, "sharedMemory must be 0 or more")
	case timeout != nil && *timeout < minimumColumnValue:
		return invalid(op, "batchTimeoutSeconds must be 0 or more")
	}
	return nil
}

// checkEnviron checks that the environ is a JSON object.
func checkEnviron(op errcode.Operation, raw []byte) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return invalid(op, "environ must be a JSON object")
	}
	return nil
}

func checkSlots(op errcode.Operation, slots []Slot) error {
	if len(slots) > MaxSlots {
		return invalid(op, fmt.Sprintf("%d resources are given, over the limit %d", len(slots), MaxSlots))
	}
	for i, s := range slots {
		if n := utf8.RuneCountInString(s.SlotName); n < 1 || n > MaxSlotNameSize {
			return invalid(op, fmt.Sprintf("a slot name has %d characters, outside 1 to %d", n, MaxSlotNameSize))
		}
		if slices.ContainsFunc(slots[:i], func(o Slot) bool { return o.SlotName == s.SlotName }) {
			return invalid(op, fmt.Sprintf("slot %q is named twice", s.SlotName))
		}
		if err := checkQuantity(op, s); err != nil {
			return err
		}
	}
	return nil
}

// checkQuantity checks a quantity: a decimal of 0 or more that numeric(24,6) holds.
func checkQuantity(op errcode.Operation, s Slot) error {
	whole, frac, hasFrac := strings.Cut(strings.TrimPrefix(s.Quantity, "+"), ".")
	digits := func(v string) bool { return strings.Trim(v, "0123456789") == "" }
	switch {
	case s.Quantity == "" || !digits(whole) || !digits(frac) || (whole == "" && frac == ""):
		return invalid(op, fmt.Sprintf("the quantity of slot %q is not a decimal number", s.SlotName))
	case len(strings.TrimLeft(whole, "0")) > maxQuantityWholeDigits || (hasFrac && len(frac) > quantityScale):
		return invalid(op, fmt.Sprintf("the quantity of slot %q has more than %d digits before or %d after the decimal point", s.SlotName, maxQuantityWholeDigits, quantityScale))
	}
	return nil
}

func checkMounts(op errcode.Operation, mounts []Mount) error {
	if len(mounts) > MaxMounts {
		return invalid(op, fmt.Sprintf("%d mounts are given, over the limit %d", len(mounts), MaxMounts))
	}
	for _, m := range mounts {
		if p := m.MountPermission; p != nil && *p != MountNone && *p != MountReadOnly && *p != MountReadWrite {
			return invalid(op, fmt.Sprintf("%q is not a mount permission", string(*p)))
		}
	}
	return nil
}

func invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// UnknownSlot is the error of a resource that names a slot no resource slot type has.
func UnknownSlot(op errcode.Operation, name string) error {
	return invalid(op, fmt.Sprintf("slot %q is not a resource slot type", name))
}

// UnknownReference is the error of an image or a vfolder that does not exist.
func UnknownReference(op errcode.Operation, what string) error {
	return invalid(op, what+" does not exist")
}

// PurgeBlocked is the conflict of a purge of a profile that a user, a project, a domain or a
// resource group still uses.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("a user, a project, a domain or a resource group still uses the session profile")
}
