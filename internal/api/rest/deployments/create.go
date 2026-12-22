package deploymentsrest

import (
	"context"
	"encoding/json"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// CreateDeployment makes a deployment with its first revision.
func (h *Handler) CreateDeployment(ctx context.Context, req gen.CreateDeploymentRequestObject) (gen.CreateDeploymentResponseObject, error) {
	b := req.Body
	in := deployment.CreateInput{
		ProjectID:       entity.NewID[entity.ProjectKind](b.ProjectId),
		ResourceGroupID: entity.NewID[entity.ResourceGroupKind](b.ResourceGroupId),
		Name:            b.Name,
		OpenToPublic:    b.OpenToPublic,
		Strategy:        b.Strategy,
	}
	if b.Tags != nil {
		in.Tags = *b.Tags
	}
	var err error
	if in.RoutePort, err = int32Ptr(errcode.Create, "route_port", b.RoutePort); err != nil {
		return nil, err
	}
	if in.ReplicaCount, err = int32Ptr(errcode.Create, "replica_count", b.ReplicaCount); err != nil {
		return nil, err
	}
	if in.RevisionHistoryLimit, err = int32Ptr(errcode.Create, "revision_history_limit", b.RevisionHistoryLimit); err != nil {
		return nil, err
	}
	if b.StrategySettings != nil {
		if in.StrategySettings, err = rawJSON(errcode.Create, "strategy_settings", *b.StrategySettings); err != nil {
			return nil, err
		}
	}
	if b.AgentIds != nil {
		for _, id := range *b.AgentIds {
			in.AgentIDs = append(in.AgentIDs, entity.NewID[entity.AgentKind](id))
		}
	}
	if in.Revision, err = revisionInput(errcode.Create, *b.InitialRevision); err != nil {
		return nil, err
	}
	in.Revision.Activate = true
	d, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateDeployment201JSONResponse(response(d)), nil
}

// ActivateDeploymentRevision makes a revision the target revision: 202, the deployment as it
// stands, which the worker deploys.
func (h *Handler) ActivateDeploymentRevision(ctx context.Context, req gen.ActivateDeploymentRevisionRequestObject) (gen.ActivateDeploymentRevisionResponseObject, error) {
	d, err := h.ops.ActivateRevision(ctx, deployment.ActivateInput{
		DeploymentID: deploymentID(req.DeploymentId),
		RevisionID:   entity.NewFieldID[deployment.RevisionKind](req.Body.RevisionId),
	})
	if err != nil {
		return nil, err
	}
	return gen.ActivateDeploymentRevision202JSONResponse(response(d)), nil
}

func int32Ptr(op errcode.Operation, field string, v *int) (*int32, error) {
	if v == nil {
		return nil, nil
	}
	n, err := deploymentapi.Int32(op, field, *v)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// rawJSON encodes a JSON value of a request.
func rawJSON(op errcode.Operation, field string, v gen.JSON) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, deploymentapi.InvalidInput(op, field+" is not JSON")
	}
	return raw, nil
}

// revisionInput converts the revision of a request.
func revisionInput(op errcode.Operation, b gen.InitialDeploymentRevisionInput) (deployment.RevisionInput, error) {
	in := deployment.RevisionInput{
		StartupCommand: b.StartupCommand, BootstrapScript: b.BootstrapScript, CallbackURL: b.CallbackUrl,
	}
	var err error
	if b.RevisionPresetId != nil {
		id := entity.NewID[entity.DeploymentPresetKind](*b.RevisionPresetId)
		in.PresetID = &id
	}
	if b.RuntimeVariantId != nil {
		id := entity.NewID[entity.RuntimeVariantKind](*b.RuntimeVariantId)
		in.RuntimeVariantID = &id
	}
	if b.ImageId != nil {
		id := entity.NewID[entity.ImageKind](*b.ImageId)
		in.ImageID = &id
	}
	if b.ClusterMode != nil {
		m, ok := deployment.ClusterModeOf(string(*b.ClusterMode))
		if !ok {
			return in, deploymentapi.InvalidInput(op, "cluster_mode is single_node or multi_node")
		}
		in.ClusterMode = &m
	}
	if in.ClusterSize, err = int32Ptr(op, "cluster_size", b.ClusterSize); err != nil {
		return in, err
	}
	if b.TerminationGracePeriod != nil {
		g := float64(*b.TerminationGracePeriod)
		in.TerminationGracePeriod = &g
	}
	if b.ResourceSlots != nil {
		for _, s := range *b.ResourceSlots {
			in.Slots = append(in.Slots, deployment.SlotInput{SlotName: s.SlotName, Quantity: s.Quantity})
		}
	}
	if b.PresetValues != nil {
		for _, v := range *b.PresetValues {
			in.PresetValues = append(in.PresetValues, deployment.PresetValueInput{
				RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](v.RuntimeVariantPresetId), Value: v.Value,
			})
		}
	}
	for field, e := range map[string]struct {
		src *gen.JSON
		dst *json.RawMessage
	}{"resource_opts": {b.ResourceOpts, &in.ResourceOpts}, "environ": {b.Environ, &in.Environ}, "model_definition": {b.ModelDefinition, &in.ModelDefinition}} {
		if e.src != nil {
			if *e.dst, err = rawJSON(op, field, *e.src); err != nil {
				return in, err
			}
		}
	}
	if m := b.ModelMountConfig; m != nil {
		mount := deployment.ModelMountInput{
			VFolderID: entity.NewID[entity.VFolderKind](m.VfolderId), Destination: m.MountDestination, Subpath: m.Subpath, DefinitionPath: m.DefinitionPath,
		}
		if m.Permission != nil {
			if mount.Permission, err = mountPermission(op, string(*m.Permission)); err != nil {
				return in, err
			}
		}
		in.ModelMount = &mount
	}
	if err = setServing(op, b, &in); err != nil {
		return in, err
	}
	if b.Mounts != nil {
		for _, x := range *b.Mounts {
			mi := deployment.MountInput{VFolderID: entity.NewID[entity.VFolderKind](x.VfolderId), Destination: x.MountDestination, Subpath: x.Subpath}
			if x.MountPermission != nil {
				if mi.Permission, err = mountPermission(op, string(*x.MountPermission)); err != nil {
					return in, err
				}
			}
			in.Mounts = append(in.Mounts, mi)
		}
	}
	return in, nil
}

// setServing converts the ports, the health check and the metrics endpoint.
func setServing(op errcode.Operation, b gen.InitialDeploymentRevisionInput, in *deployment.RevisionInput) error {
	if b.Ports != nil {
		for _, p := range *b.Ports {
			n, err := deploymentapi.Int32(op, "port", p.Port)
			if err != nil {
				return err
			}
			in.Ports = append(in.Ports, deployment.Port{Port: n, Protocol: deployment.PortProtocol(p.Protocol)})
		}
	}
	if m := b.MetricsEndpoint; m != nil {
		n, err := deploymentapi.Int32(op, "port", m.Port)
		if err != nil {
			return err
		}
		in.MetricsEndpoint = &deployment.MetricsEndpoint{Port: n, Path: m.Path}
	}
	h := b.HealthCheck
	if h == nil {
		return nil
	}
	port, err := deploymentapi.Int32(op, "port", h.Port)
	if err != nil {
		return err
	}
	check := deployment.HealthCheckInput{Port: port, Path: h.Path, Interval: h.Interval, InitialDelay: h.InitialDelay, MaxWaitTime: h.MaxWaitTime}
	if check.MaxRetries, err = int32Ptr(op, "max_retries", h.MaxRetries); err != nil {
		return err
	}
	if check.ExpectedStatusCode, err = int32Ptr(op, "expected_status_code", h.ExpectedStatusCode); err != nil {
		return err
	}
	in.HealthCheck = &check
	return nil
}

func mountPermission(op errcode.Operation, name string) (*string, error) {
	p, ok := deployment.MountPermissionOf(name)
	if !ok {
		return nil, deploymentapi.InvalidInput(op, "the mount permission is read_only or read_write")
	}
	return &p, nil
}
