package deployment

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
)

// RevisionDraft is what completion reads of a revision whose content is not complete.
type RevisionDraft struct {
	// HasSlots and HasMounts are whether the revision has a resource slot and a mount of its own,
	// the model folder included.
	HasSlots, HasMounts bool
	// Environ and ResourceOpts are the JSON objects of the revision.
	Environ, ResourceOpts []byte
	BootstrapScript       *string
	// CudaShareUnitMemory is the memory in bytes of one cuda.shares in the resource group of the
	// deployment. Zero is resourceopts.DefaultCudaShareUnitMemory.
	CudaShareUnitMemory int64
	// Entrypoint and Cmd are those of the image, nil when they are not saved.
	Entrypoint, Cmd []string
	// ServicePorts is the value of the label `ai.backend.service-ports` of the image.
	ServicePorts string
}

// Completion is the values of a complete revision that the session profiles and the image give.
// The startup command of a profile is not one of them.
type Completion struct {
	Content RevisionContent
	// Slots and CudaDevices are the converted slots of the profiles. Slots is empty when the
	// revision has its own or no profile has one.
	Slots       []resourceopts.Slot
	CudaDevices int32
	// Environ, ResourceOpts and BootstrapScript are those of the revision with the values of
	// the profiles it did not set.
	Environ, ResourceOpts []byte
	BootstrapScript       *string
	// Mounts are the mounts of the profiles, none when the revision has its own. The caller
	// decides which of them the revision takes (ProfileMounts).
	Mounts []sessionvalues.MountInput
}

// CompleteRevision merges the session profiles, in the order of the lookup of the store, into a
// revision: the values a replica takes from them at its creation. It decides no permission.
func CompleteRevision(d RevisionDraft, profiles []sessionvalues.Profile) (Completion, error) {
	merged := sessionvalues.Merge(profiles)
	out := Completion{
		Content: RevisionContent{
			UID: merged.UID, MainGID: merged.MainGID, SupplementaryGIDs: merged.SupplementaryGIDs,
			UseSudo: merged.UseSudo != nil && *merged.UseSudo, Interpolation: merged.Interpolation,
			ImageCommand: sessionvalues.ImageCommand(d.Entrypoint, d.Cmd), ServicePorts: d.ServicePorts,
		},
		Environ: d.Environ, ResourceOpts: d.ResourceOpts, BootstrapScript: d.BootstrapScript,
	}
	if out.BootstrapScript == nil {
		out.BootstrapScript = merged.BootstrapScript
	}
	if !d.HasMounts {
		out.Mounts = merged.Mounts
	}
	if !d.HasSlots && len(merged.Slots) > 0 {
		unit := d.CudaShareUnitMemory
		if unit == 0 {
			unit = resourceopts.DefaultCudaShareUnitMemory
		}
		gpu, err := resourceopts.ConvertGPUSlots(merged.Slots, unit)
		if err != nil {
			return Completion{}, err
		}
		out.Slots, out.CudaDevices = gpu.Slots, gpu.Devices
	}
	var err error
	if out.Environ, err = completeEnviron(d.Environ, merged.Environ); err != nil {
		return Completion{}, err
	}
	if out.ResourceOpts, err = completeResourceOpts(d.ResourceOpts, merged.Shmem); err != nil {
		return Completion{}, err
	}
	if err := checkReplicaReads(out.Environ, out.ResourceOpts); err != nil {
		return Completion{}, err
	}
	return out, nil
}

// checkReplicaReads refuses an environment or resource options a replica cannot read, also when
// no profile changes them.
func checkReplicaReads(environ, opts []byte) error {
	kept, _ := resourceopts.SplitEnviron(environ)
	var values map[string]string
	if len(kept) > 0 {
		if err := json.Unmarshal(kept, &values); err != nil {
			return fmt.Errorf("the environment of the revision is not an object of text values: %w", err)
		}
	}
	_, err := resourceopts.StoredShmem(opts)
	return err
}

// completeEnviron gives the environment of the profiles to a revision with no name a kernel
// takes.
func completeEnviron(raw []byte, profile []sessionvalues.EnvironInput) ([]byte, error) {
	if len(profile) == 0 {
		return raw, nil
	}
	kept, _ := resourceopts.SplitEnviron(raw)
	own := map[string]json.RawMessage{}
	if len(kept) > 0 {
		if err := json.Unmarshal(kept, &own); err != nil {
			return nil, fmt.Errorf("the environment of the revision is not an object: %w", err)
		}
	}
	if len(own) > 0 {
		return raw, nil
	}
	values := make(map[string]string, len(profile))
	for _, e := range profile {
		values[e.Key] = e.Value
	}
	return json.Marshal(values)
}

// completeResourceOpts sets the shared memory of the profiles on options that give none, as
// text, the form the API takes. A shared memory of 0 is kept (resourceopts.StoredShmem).
func completeResourceOpts(raw []byte, shmem *int64) ([]byte, error) {
	if shmem == nil {
		return raw, nil
	}
	opts := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &opts); err != nil {
			return nil, fmt.Errorf("the resource options of the revision are not an object: %w", err)
		}
	}
	if _, ok := opts["shmem"]; ok {
		return raw, nil
	}
	if opts == nil {
		opts = map[string]json.RawMessage{}
	}
	opts["shmem"] = json.RawMessage(strconv.Quote(strconv.FormatInt(*shmem, 10)))
	return json.Marshal(opts)
}

// ProfileMounts turns the profile mounts a revision takes into its mounts, each with the
// destination of its vfolder name in names when the profile gives none. Two mounts of one
// destination are an error.
func ProfileMounts(mounts []sessionvalues.MountInput, names map[entity.VFolderID]string) ([]MountInput, error) {
	out := make([]MountInput, 0, len(mounts))
	taken := make(map[string]bool, len(mounts))
	for _, m := range mounts {
		m = m.WithDefaultDestination(names[m.VFolderID])
		if taken[m.Destination()] {
			return nil, fmt.Errorf("mount destination %s is given twice", m.Destination())
		}
		taken[m.Destination()] = true
		out = append(out, MountInput{VFolderID: m.VFolderID, Destination: m.MountDestination, Subpath: m.Subpath, Permission: m.Permission})
	}
	return out, nil
}
