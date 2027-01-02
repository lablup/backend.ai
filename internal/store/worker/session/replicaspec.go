package workersession

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

func (r *ReplicaSessions) mountPlaces(ctx context.Context, tx pgx.Tx, mounts []session.MountInput) (map[entity.VFolderID]sqlgen.ListReplicaMountPlacesRow, error) {
	if len(mounts) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(mounts))
	for i, m := range mounts {
		ids[i] = m.VFolderID.UUID()
	}
	rows, err := r.q.ListReplicaMountPlaces(ctx, tx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the places of the folders: %w", err)
	}
	out := make(map[entity.VFolderID]sqlgen.ListReplicaMountPlacesRow, len(rows))
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, nil
}

// containerSource is what the content of a container is made from.
type containerSource struct {
	in      deployment.ReplicaSession
	settled settled
	main    session.PlannedGroup
	places  map[entity.VFolderID]sqlgen.ListReplicaMountPlacesRow
}

func (r *ReplicaSessions) containerSpec(ctx context.Context, tx pgx.Tx, s containerSource) (deployment.ContainerResult, error) {
	var none deployment.ContainerResult
	plan, main, in := s.settled.plan, s.main, s.in
	img := s.settled.images[main.ImageID]
	source, err := r.q.GetReplicaImageSource(ctx, tx, main.ImageID)
	if err != nil {
		return none, fmt.Errorf("read the registry of the image: %w", err)
	}
	serving, err := r.q.GetReplicaRevisionServing(ctx, tx, in.RevisionID)
	if err != nil {
		return none, fmt.Errorf("read the ports and the health check of the revision: %w", err)
	}
	user := in.OwnerID
	out := container.ContainerSpec{
		Image: container.Image{Name: img.Name, Architecture: img.Architecture},
		Start: container.Start{RuntimePath: source.RuntimePath},
		User:  container.ContainerUser{UID: plan.UID, GID: plan.MainGID, Groups: plan.SupplementaryGIDs, Sudo: plan.UseSudo},
		Owner: container.Owner{User: &user, Domain: in.DomainID, Project: in.ProjectID, ResourceGroup: in.ResourceGroupID},
	}
	if source.RegistryID != uuid.Nil {
		id := entity.NewID[entity.ContainerRegistryKind](source.RegistryID)
		out.Image.Registry = &id
	}
	if main.StartupCommand != nil {
		out.Start.Script = *main.StartupCommand
	}
	if out.Start.Script == "" {
		out.Start.ImageCommand = imageCommand(in.Content, img)
	}
	if main.BootstrapScript != nil {
		out.Start.Bootstrap = *main.BootstrapScript
	}
	if len(main.Environ) > 0 {
		out.SecretEnv = make(map[string]string, len(main.Environ))
		for _, e := range main.Environ {
			out.SecretEnv[e.Key] = e.Value
		}
	}
	if main.Shmem != nil {
		out.SharedMem = *main.Shmem
	}
	for _, res := range main.Resources {
		out.Resources = append(out.Resources, container.Resource{
			SlotTypeID: s.settled.slotTypes[res.SlotName], SlotName: res.SlotName, Quantity: res.Quantity,
		})
	}
	if main.AsksGPU() {
		if out.Devices, err = r.deviceRequest(ctx, tx, in.ResourceGroupID, main); err != nil {
			return none, err
		}
		if main.CudaDevices > 0 && out.Devices.MemoryBytes == 0 {
			return deployment.ContainerResult{Refusal: "no agent of the resource group has a GPU of the asked model"}, nil
		}
	}
	for _, m := range main.Mounts {
		out.Mounts = append(out.Mounts, containerMount(m, s.places[m.VFolderID]))
	}
	slices.SortFunc(out.Mounts, func(a, b container.Mount) int { return strings.Compare(a.Destination, b.Destination) })
	for _, a := range replicaApps(in.Content, main) {
		out.Apps = append(out.Apps, container.App{Name: a.Name, Protocol: container.AppProtocol(a.Protocol), Port: a.Port})
	}
	for _, p := range slices.Concat(serving.Ports, main.PreopenPorts) {
		if !slices.Contains(out.Ports, p) {
			out.Ports = append(out.Ports, p)
		}
	}
	// The columns of the health check are all NULL or none is.
	if serving.HealthCheckPort.Valid {
		out.Health = &container.HealthCheck{
			Port: serving.HealthCheckPort.Int32, Path: serving.HealthCheckPath.String, Interval: serving.HealthCheckInterval.Float64,
			MaxRetries: serving.HealthCheckMaxRetries.Int32, InitialDelay: serving.HealthCheckInitialDelay.Float64,
			MaxWaitTime: serving.HealthCheckMaxWaitTime.Float64, ExpectedStatusCode: serving.HealthCheckExpectedStatusCode.Int32,
		}
	}
	return deployment.ContainerResult{Spec: out, Drain: time.Duration(serving.TerminationGracePeriod * float64(time.Second))}, nil
}

// deviceRequest is the condition of the GPUs. No node is known yet, so whole devices take the
// memory of the smallest device of the resource group that fits the model, as the claim of a
// session takes the memory of a device. A share asks for the memory of its slot only.
func (r *ReplicaSessions) deviceRequest(ctx context.Context, tx pgx.Tx, group entity.ResourceGroupID, main session.PlannedGroup) (*container.DeviceRequest, error) {
	out := &container.DeviceRequest{Count: main.CudaDevices}
	if main.CudaDevices > 0 {
		var model uuid.NullUUID
		if main.DeviceModelID != nil {
			model = uuid.NullUUID{UUID: main.DeviceModelID.UUID(), Valid: true}
		}
		memory, err := r.q.GetReplicaDeviceMemory(ctx, tx, sqlgen.GetReplicaDeviceMemoryParams{ResourceGroupID: group, DeviceModelID: model})
		if err != nil {
			return nil, fmt.Errorf("read the memory of the devices of the resource group: %w", err)
		}
		out.MemoryBytes = memory
	}
	if main.DeviceModelID == nil {
		return out, nil
	}
	names, err := r.q.ListReplicaDeviceModelNames(ctx, tx, *main.DeviceModelID)
	if err != nil {
		return nil, fmt.Errorf("read the names of the device model: %w", err)
	}
	out.Model = &container.DeviceModel{}
	for _, n := range names {
		out.Model.Names = append(out.Model.Names, container.DeviceModelName{Driver: n.Driver, Name: n.ModelName})
	}
	return out, nil
}

// containerMount makes the mount of a kernel request of the session (KernelSpecs): the
// directory of the owner for a `.local` vfolder of a project that is not personal.
func containerMount(m session.MountInput, place sqlgen.ListReplicaMountPlacesRow) container.Mount {
	subpath := ""
	if m.Subpath != nil {
		subpath = *m.Subpath
	}
	kind := container.MountVFolder
	if place.UserDirectory {
		kind = container.MountUserDirectory
	}
	return container.Mount{
		VFolderID: m.VFolderID, VolumeID: place.StorageVolumeID, VolumePath: place.RelativePath.String, Subpath: subpath,
		Destination: m.Destination(), Permission: deref(m.Permission, session.DefaultMountPermission), Kind: kind,
	}
}
