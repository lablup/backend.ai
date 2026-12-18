package schedulingprofilestore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/schedulingprofile/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of a scheduling profile: the row and its node, created
// in the global scope.
type createSpec struct {
	s  *Store
	in schedulingprofile.CreateInput
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (schedulingprofile.Profile, error) {
	in := c.in
	p := sqlgen.CreateSchedulingProfileParams{
		Name:                                     in.Name,
		Scheduler:                                in.SchedulerName(),
		SchedulerSettings:                        settingsJSON(in.SchedulerSettings),
		AgentSelector:                            in.AgentSelectorName(),
		AgentSelectorSettings:                    settingsJSON(in.AgentSelectorSettings),
		PendingTimeoutSeconds:                    float8(in.PendingTimeoutSeconds),
		AllowFractionalResourceFragmentation:     boolean(in.AllowFractionalResourceFragmentation),
		DefaultTier:                              int4(in.DefaultTier),
		DefaultPriority:                          int4(in.DefaultPriority),
		DefaultIsPreemptible:                     boolean(in.DefaultIsPreemptible),
		DefaultAgentSelectionPolicy:              policyText(in.DefaultAgentSelectionPolicy),
		CudaShareUnitMemory:                      bigint(in.CudaShareUnitMemory),
		HandlerOptions:                           settingsJSON(in.HandlerOptions),
		DeploymentDefaultAgentSelectionPolicy:    policyText(in.Deployment.DefaultAgentSelectionPolicy),
		DeploymentDefaultDeployingTimeoutSeconds: int4(in.Deployment.DefaultDeployingTimeoutSeconds),
		DeploymentRouteCleanupTargetStatuses:     statusNames(in.Deployment.RouteCleanupTargetStatuses),
		PreemptionEnabled:                        boolean(in.Preemption.Enabled),
		PreemptionOrder:                          text((*string)(in.Preemption.Order)),
		PreemptionMode:                           text((*string)(in.Preemption.Mode)),
		PreemptionMinRuntimeSeconds:              float8(in.Preemption.MinRuntimeSeconds),
		PreemptionVictimScope:                    text((*string)(in.Preemption.VictimScope)),
		FairShareHalfLifeDays:                    int4(in.FairShare.HalfLifeDays),
		FairShareLookbackDays:                    int4(in.FairShare.LookbackDays),
		FairShareDefaultWeight:                   text(in.FairShare.DefaultWeight),
	}
	id, err := c.s.q.CreateSchedulingProfile(ctx, tx, p)
	if err != nil {
		return schedulingprofile.Profile{}, db.TranslateError(err, schedulingprofile.Type(), errcode.Create)
	}
	return c.s.rows.Read(ctx, tx, id, errcode.Create)
}

func (createSpec) Target(p schedulingprofile.Profile) entity.RuntimeID { return p.ID.Runtime() }

func (c createSpec) CreatedIn(schedulingprofile.Profile) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	s  *Store
	id entity.SchedulingProfileID
	in schedulingprofile.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[schedulingprofile.Profile], error) {
	cur, err := u.s.lock(ctx, tx, u.id, errcode.Update)
	if err != nil {
		return row.Updated[schedulingprofile.Profile]{}, err
	}
	in := u.in
	if err := in.Validate(u.s.kinds, cur); err != nil {
		return row.Updated[schedulingprofile.Profile]{}, err
	}
	p := sqlgen.UpdateSchedulingProfileParams{
		ID:                                       u.id,
		Name:                                     text(in.Name),
		Scheduler:                                text(in.Scheduler),
		AgentSelector:                            text(in.AgentSelector),
		PendingTimeoutSeconds:                    float8(in.PendingTimeoutSeconds),
		AllowFractionalResourceFragmentation:     boolean(in.AllowFractionalResourceFragmentation),
		DefaultTier:                              int4(in.DefaultTier),
		DefaultPriority:                          int4(in.DefaultPriority),
		DefaultIsPreemptible:                     boolean(in.DefaultIsPreemptible),
		DefaultAgentSelectionPolicy:              policyText(in.DefaultAgentSelectionPolicy),
		CudaShareUnitMemory:                      bigint(in.CudaShareUnitMemory),
		DeploymentDefaultAgentSelectionPolicy:    policyText(in.Deployment.DefaultAgentSelectionPolicy),
		DeploymentDefaultDeployingTimeoutSeconds: int4(in.Deployment.DefaultDeployingTimeoutSeconds),
		DeploymentRouteCleanupTargetStatuses:     statusNames(in.Deployment.RouteCleanupTargetStatuses),
		PreemptionEnabled:                        boolean(in.Preemption.Enabled),
		PreemptionOrder:                          text((*string)(in.Preemption.Order)),
		PreemptionMode:                           text((*string)(in.Preemption.Mode)),
		PreemptionMinRuntimeSeconds:              float8(in.Preemption.MinRuntimeSeconds),
		PreemptionVictimScope:                    text((*string)(in.Preemption.VictimScope)),
		FairShareHalfLifeDays:                    int4(in.FairShare.HalfLifeDays),
		FairShareLookbackDays:                    int4(in.FairShare.LookbackDays),
		FairShareDefaultWeight:                   text(in.FairShare.DefaultWeight),
	}
	if in.SchedulerSettings != nil {
		p.SchedulerSettings = in.SchedulerSettings.JSON()
	}
	if in.AgentSelectorSettings != nil {
		p.AgentSelectorSettings = in.AgentSelectorSettings.JSON()
	}
	if in.HandlerOptions != nil {
		p.HandlerOptions = in.HandlerOptions.JSON()
	}
	id, err := u.s.q.UpdateSchedulingProfile(ctx, tx, p)
	if err != nil {
		return row.Updated[schedulingprofile.Profile]{}, db.TranslateError(err, schedulingprofile.Type(), errcode.Update)
	}
	got, err := u.s.rows.Read(ctx, tx, id, errcode.Update)
	if err != nil {
		return row.Updated[schedulingprofile.Profile]{}, err
	}
	return row.Updated[schedulingprofile.Profile]{Value: got, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// touchSpec is the row.Updater of a replacement of the weights: it moves updated_at.
type touchSpec struct {
	s  *Store
	id entity.SchedulingProfileID
}

func (t touchSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[schedulingprofile.Profile], error) {
	id, err := t.s.q.TouchSchedulingProfile(ctx, tx, t.id)
	if err != nil {
		return row.Updated[schedulingprofile.Profile]{}, db.TranslateError(err, schedulingprofile.Type(), errcode.Update)
	}
	got, err := t.s.rows.Read(ctx, tx, id, errcode.Update)
	if err != nil {
		return row.Updated[schedulingprofile.Profile]{}, err
	}
	return row.Updated[schedulingprofile.Profile]{Value: got, Change: row.Changed}, nil
}

func (touchSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a scheduling profile.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.SchedulingProfileID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteSchedulingProfile(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, schedulingprofile.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{isDefault(p), inUse(p)} }

// isDefault holds for the default profile: the default of a new resource group.
type isDefault struct {
	q  *sqlgen.Queries
	id entity.SchedulingProfileID
}

func (c isDefault) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	v, err := c.q.SchedulingProfileIsDefault(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, schedulingprofile.Type(), errcode.Purge)
	}
	return v, nil
}

func (isDefault) Err() error { return schedulingprofile.PurgeDefaultBlocked() }

// inUse holds while a resource group names the profile.
type inUse struct {
	q  *sqlgen.Queries
	id entity.SchedulingProfileID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.SchedulingProfileInUse(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, schedulingprofile.Type(), errcode.Purge)
	}
	return used, nil
}

func (inUse) Err() error { return schedulingprofile.PurgeBlocked() }

func settingsJSON(s *entityext.Settings) []byte {
	if s == nil {
		return []byte(`{}`)
	}
	return s.JSON()
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func policyText(p *schedulingprofile.AgentSelectionPolicy) pgtype.Text {
	return text((*string)(p))
}

func boolean(b *bool) pgtype.Bool {
	if b == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *b, Valid: true}
}

func int4(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

func bigint(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func float8(v *float64) pgtype.Float8 {
	if v == nil {
		return pgtype.Float8{}
	}
	return pgtype.Float8{Float64: *v, Valid: true}
}

func statusNames(in []schedulingprofile.RouteHealthStatus) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = string(s)
	}
	return out
}

func insertWeights(id entity.SchedulingProfileID, names, weights []string) sqlgen.InsertSchedulingProfileWeightsParams {
	return sqlgen.InsertSchedulingProfileWeightsParams{ID: id.UUID(), SlotNames: names, Weights: weights}
}
