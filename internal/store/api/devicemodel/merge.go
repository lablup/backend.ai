package devicemodelstore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/devicemodel/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Merge moves the model names, the node devices, the kernels, the kernel group requests, the
// recipe device supports, the revisions of deployments and model deployments and the waiting
// deployment group components of SourceID to TargetID, purges SourceID and returns TargetID. The
// audit records name both. It needs
// the UPDATE of the target and the HARD_DELETE of the source. Device models of different memory
// are InvalidInput, and a kernel or a replica that waits for the allocation of a GPU of either is a
// Conflict.
func (s *Store) Merge(ctx context.Context, in devicemodel.MergeInput) (devicemodel.DeviceModel, error) {
	if err := in.Validate(); err != nil {
		return devicemodel.DeviceModel{}, err
	}
	return pipeline.Write(ctx, s.std.Pipeline, mergeWrite{s: s, in: in})
}

type mergeWrite struct {
	s  *Store
	in devicemodel.MergeInput
}

func (w mergeWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: devicemodel.MergeOperation(), ID: w.in.TargetID.Runtime()}
}

func (w mergeWrite) References() []rbac.Requirement {
	return []rbac.Requirement{rbac.SingleRequirement{Op: devicemodel.MergeSourceOperation(), ID: w.in.SourceID.Runtime()}}
}

func (w mergeWrite) AuditDetail() string { return "merged " + w.in.SourceID.String() }

// AuditTargets adds the source to the target of the requirement.
func (w mergeWrite) AuditTargets(devicemodel.DeviceModel) []entity.RuntimeID {
	return []entity.RuntimeID{w.in.SourceID.Runtime()}
}

func (w mergeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (devicemodel.DeviceModel, error) {
	var none devicemodel.DeviceModel
	got, err := w.lock(ctx, tx)
	if err != nil {
		return none, err
	}
	if err := devicemodel.CheckMergeable(got.target, got.source); err != nil {
		return none, err
	}
	// The locks stop a new reference to either device model, so the statements below see all.
	waits, err := w.s.q.SubjectWaitsForDevice(ctx, tx, sqlgen.SubjectWaitsForDeviceParams{TargetID: &w.in.TargetID, SourceID: &w.in.SourceID})
	if err != nil {
		return none, db.TranslateError(err, devicemodel.Type(), errcode.Update)
	}
	if waits {
		return none, devicemodel.MergeBlocked()
	}
	if err := w.move(ctx, tx); err != nil {
		return none, db.TranslateError(err, devicemodel.Type(), errcode.Update)
	}
	if _, err := row.Purge(ctx, w.s.std.Graph, tx, purgeSpec{q: w.s.q, id: w.in.SourceID}); err != nil {
		return none, err
	}
	return got.target, nil
}

// locked is the two device models of a merge.
type locked struct {
	target, source devicemodel.DeviceModel
}

// lock locks both device models in the order of their ids, so two merges do not deadlock.
func (w mergeWrite) lock(ctx context.Context, tx pgx.Tx) (locked, error) {
	first, second := w.in.TargetID, w.in.SourceID
	a, b := first.UUID(), second.UUID()
	if bytes.Compare(a[:], b[:]) > 0 {
		first, second = second, first
	}
	one, err := w.s.rows.Lock(ctx, tx, first, errcode.Update)
	if err != nil {
		return locked{}, err
	}
	two, err := w.s.rows.Lock(ctx, tx, second, errcode.Update)
	if err != nil {
		return locked{}, err
	}
	if one.ID == w.in.TargetID {
		return locked{target: one, source: two}, nil
	}
	return locked{target: two, source: one}, nil
}

func (w mergeWrite) move(ctx context.Context, tx pgx.Tx) error {
	q, from, to := w.s.q, w.in.SourceID, w.in.TargetID
	if err := q.MoveDeviceModelNames(ctx, tx, sqlgen.MoveDeviceModelNamesParams{SourceID: from, TargetID: to}); err != nil {
		return err
	}
	if err := q.MoveAgentDevices(ctx, tx, sqlgen.MoveAgentDevicesParams{SourceID: &from, TargetID: &to}); err != nil {
		return err
	}
	if err := q.MoveKernels(ctx, tx, sqlgen.MoveKernelsParams{SourceID: &from, TargetID: &to}); err != nil {
		return err
	}
	if err := q.DeleteOverlappingRecipeDeviceSupports(ctx, tx, sqlgen.DeleteOverlappingRecipeDeviceSupportsParams{SourceID: &from, TargetID: &to}); err != nil {
		return err
	}
	if err := q.MoveRecipeDeviceSupports(ctx, tx, sqlgen.MoveRecipeDeviceSupportsParams{SourceID: &from, TargetID: &to}); err != nil {
		return err
	}
	if err := q.MoveKernelGroups(ctx, tx, sqlgen.MoveKernelGroupsParams{SourceID: &from, TargetID: &to}); err != nil {
		return err
	}
	if err := q.MoveDeploymentRevisions(ctx, tx, sqlgen.MoveDeploymentRevisionsParams{SourceID: &from, TargetID: &to}); err != nil {
		return err
	}
	if err := q.MoveModelRevisions(ctx, tx, sqlgen.MoveModelRevisionsParams{SourceID: &from, TargetID: &to}); err != nil {
		return err
	}
	return w.moveComponents(ctx, tx)
}

// moveComponents rewrites the stored values of the components waiting to be made. No row of a
// group is locked: the worker holds it while its insert waits for the device model, and then
// fails on the purged id and reads the new values on its next pass.
func (w mergeWrite) moveComponents(ctx context.Context, tx pgx.Tx) error {
	rows, err := w.s.q.WaitingComponentsOfDeviceModel(ctx, tx, w.in.SourceID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var spec deployment.DeploymentGroupSpec
		if err := json.Unmarshal(r.Spec, &spec); err != nil {
			return fmt.Errorf("read the stored values of the component %s: %w", r.ID, err)
		}
		// The worker refuses another format, and reading it here would drop its fields.
		if spec.Version != deployment.DeploymentGroupSpecVersion {
			continue
		}
		spec.ReplaceDeviceModel(w.in.SourceID, w.in.TargetID)
		raw, err := json.Marshal(spec)
		if err != nil {
			return fmt.Errorf("write the stored values of the component %s: %w", r.ID, err)
		}
		if err := w.s.q.SetComponentSpec(ctx, tx, sqlgen.SetComponentSpecParams{ID: r.ID, Spec: raw}); err != nil {
			return err
		}
	}
	return nil
}
