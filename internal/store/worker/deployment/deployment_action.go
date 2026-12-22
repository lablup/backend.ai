package workerdeployment

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// routeKind is the external kind of the route object of a deployment.
const routeKind = "route"

// completions returns the completion rows of the targets whose last row of the phase is a
// failure, so the next failure counts from 1.
func (s *Store) completions(ctx context.Context, tx pgx.Tx, targets []entity.RuntimeID, key phaseKey) ([]history.StateChange, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, 0, len(targets))
	byID := make(map[uuid.UUID]entity.RuntimeID, len(targets))
	for _, t := range targets {
		ids = append(ids, t.UUID)
		byID[t.UUID] = t
	}
	failed, err := s.q.FailedTargets(ctx, tx, sqlgen.FailedTargetsParams{
		Ids: ids, TargetType: string(targets[0].Type), Phase: key.phase, State: key.state})
	if err != nil {
		return nil, fmt.Errorf("read the last row of %s: %w", key.phase, err)
	}
	out := make([]history.StateChange, 0, len(failed))
	for _, id := range failed {
		out = append(out, completion(byID[id], key))
	}
	return out, nil
}

// recordCompletions writes the completion rows of targets.
func (s *Store) recordCompletions(ctx context.Context, tx pgx.Tx, targets []entity.RuntimeID, key phaseKey) error {
	changes, err := s.completions(ctx, tx, targets, key)
	if err != nil {
		return err
	}
	return s.history.Record(ctx, tx, history.Changes{States: changes})
}

func deploymentRuntimes(ids []entity.DeploymentID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

// PrepareCandidates returns at most limit deploying deployments that have no replica group
// for their target revision.
func (s *Store) PrepareCandidates(ctx context.Context, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error) {
	sc := candidates(nil, deploymentUUIDs(in.Skip), in.Backoff, in.Limit)
	ids, err := s.prepareScan(ctx, s.pool, sc)
	if err != nil {
		return nil, fmt.Errorf("find the deployments to prepare: %w", err)
	}
	out := make([]entity.DeploymentID, 0, len(ids))
	for _, r := range ids {
		out = append(out, r.ID)
	}
	return out, nil
}

func (s *Store) prepareScan(ctx context.Context, db sqlgen.DBTX, sc scan) ([]sqlgen.PrepareTargetsRow, error) {
	return s.q.PrepareTargets(ctx, db, sqlgen.PrepareTargetsParams{
		Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// PrepareTargets makes the replica group of the target revision of the deploying deployments
// of ids. A rolling deployment, and the first deployment, aim the primary group at the
// revision; blue_green and canary give a new group (and the session group of its sessions)
// to the target and let the group of an older target end, with the primary group taking all
// the traffic again. A target that is the current revision of the primary group only drops
// the target group. It returns the ids it changed.
func (s *Store) PrepareTargets(ctx context.Context, ids []entity.DeploymentID) ([]entity.DeploymentID, error) {
	var prepared []entity.DeploymentID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockDeploying(ctx, tx, sqlgen.LockDeployingParams{Ids: deploymentUUIDs(ids), State: string(deployment.StateDeploying)})
		if err != nil {
			return fmt.Errorf("lock the deployments: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		rows, err := s.prepareScan(ctx, tx, check(deploymentUUIDs(locked)))
		if err != nil {
			return fmt.Errorf("check the deployments to prepare: %w", err)
		}
		for _, r := range rows {
			if err := s.prepare(ctx, tx, r); err != nil {
				return err
			}
			prepared = append(prepared, r.ID)
		}
		return s.recordCompletions(ctx, tx, deploymentRuntimes(prepared), phaseKey{string(deployment.StateDeploying), deployment.PhasePrepareTarget})
	})
	if err != nil {
		return nil, err
	}
	if len(prepared) > 0 {
		s.notify(groupType(), replicaType())
	}
	return prepared, nil
}

func (s *Store) prepare(ctx context.Context, tx pgx.Tx, r sqlgen.PrepareTargetsRow) error {
	if r.InPlace.Bool {
		if err := s.q.RetargetGroup(ctx, tx, sqlgen.RetargetGroupParams{
			TargetRevision: r.TargetRevisionID.UUID, Replicas: r.Replicas, ID: r.PrimaryGroupID.UUID}); err != nil {
			return fmt.Errorf("aim the replica group of %s at the target revision: %w", r.ID, err)
		}
		// state_changed_at is the clock of deploying_timeout_seconds.
		if err := s.q.RestartDeployingClock(ctx, tx, r.ID); err != nil {
			return fmt.Errorf("restart the deploying clock of %s: %w", r.ID, err)
		}
		return nil
	}
	// The writes of the groups come before the changes of the key columns of the deployment
	// (ClearTargetGroup, SetTargetGroup): changing a unique column takes a lock that conflicts
	// with the key share lock of a replica insert in the scaling of a group.
	if r.TargetGroupID.Valid {
		if err := s.q.SetGroupWeight(ctx, tx, sqlgen.SetGroupWeightParams{Weight: deployment.MaxTrafficWeight, ID: r.PrimaryGroupID.UUID}); err != nil {
			return fmt.Errorf("give the primary replica group of %s all the traffic: %w", r.ID, err)
		}
		if err := s.q.SetGroupWeight(ctx, tx, sqlgen.SetGroupWeightParams{Weight: 0, ID: r.TargetGroupID.UUID}); err != nil {
			return fmt.Errorf("take the traffic from the old target replica group of %s: %w", r.ID, err)
		}
		if err := s.q.ClearTargetGroup(ctx, tx, r.ID); err != nil {
			return fmt.Errorf("let the replica group of the old target of %s end: %w", r.ID, err)
		}
		if r.TargetRevisionID == r.CurrentRevisionID {
			return nil
		}
	}
	sg, err := row.Create(ctx, s.graph, tx, sessionGroupCreator{q: s.q, project: r.ProjectID, owner: r.OwnerID})
	if err != nil {
		return fmt.Errorf("create the session group of %s: %w", r.ID, err)
	}
	group, err := s.q.InsertTargetReplicaGroup(ctx, tx, sqlgen.InsertTargetReplicaGroupParams{
		DeploymentID: r.ID, TargetRevisionID: r.TargetRevisionID, Replicas: r.Replicas, SessionGroupID: sg})
	if err != nil {
		return fmt.Errorf("create the replica group of %s: %w", r.ID, err)
	}
	if err := s.q.SetTargetGroup(ctx, tx, sqlgen.SetTargetGroupParams{GroupID: uuid.NullUUID{UUID: group, Valid: true}, ID: r.ID}); err != nil {
		return fmt.Errorf("set the target replica group of %s: %w", r.ID, err)
	}
	return nil
}

// sessionGroupCreator inserts the session group of a replica group, owned by the project and
// the owner of the deployment.
type sessionGroupCreator struct {
	q       *sqlgen.Queries
	project entity.ProjectID
	owner   entity.UserID
}

func (c sessionGroupCreator) Insert(ctx context.Context, tx pgx.Tx) (entity.SessionGroupID, error) {
	return c.q.InsertSessionGroup(ctx, tx, sqlgen.InsertSessionGroupParams{ProjectID: c.project, OwnerID: c.owner})
}

func (sessionGroupCreator) Target(v entity.SessionGroupID) entity.RuntimeID { return v.Runtime() }

func (c sessionGroupCreator) CreatedIn(entity.SessionGroupID) []entity.RuntimeID {
	return []entity.RuntimeID{c.project.Runtime(), c.owner.Runtime()}
}

func (sessionGroupCreator) Preconditions() []row.Precondition { return nil }

// TrafficCandidates returns at most limit deploying deployments whose target replica group is
// ready and whose strategy moves the traffic or waits for the user to.
func (s *Store) TrafficCandidates(ctx context.Context, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error) {
	rows, err := s.trafficScan(ctx, s.pool, candidates(nil, deploymentUUIDs(in.Skip), in.Backoff, in.Limit))
	if err != nil {
		return nil, fmt.Errorf("find the deployments to move the traffic of: %w", err)
	}
	out := make([]entity.DeploymentID, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out, nil
}

func (s *Store) trafficScan(ctx context.Context, db sqlgen.DBTX, sc scan) ([]sqlgen.TrafficTargetsRow, error) {
	return s.q.TrafficTargets(ctx, db, sqlgen.TrafficTargetsParams{
		Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// ShiftTraffic moves the traffic of the deployments of ids to the target replica group as the
// strategy says. A target group at the full weight becomes the primary group in the same
// transaction.
func (s *Store) ShiftTraffic(ctx context.Context, ids []entity.DeploymentID) (deployment.Shifted, error) {
	var out deployment.Shifted
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockDeploying(ctx, tx, sqlgen.LockDeployingParams{Ids: deploymentUUIDs(ids), State: string(deployment.StateDeploying)})
		if err != nil {
			return fmt.Errorf("lock the deployments: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		rows, err := s.trafficScan(ctx, tx, check(deploymentUUIDs(locked)))
		if err != nil {
			return fmt.Errorf("check the deployments to move the traffic of: %w", err)
		}
		for _, r := range rows {
			changed, err := s.shift(ctx, tx, r)
			if err != nil {
				return err
			}
			if changed {
				out.Moved = append(out.Moved, r.ID)
			} else {
				out.Waiting = append(out.Waiting, r.ID)
			}
		}
		return s.recordCompletions(ctx, tx, deploymentRuntimes(out.Moved), phaseKey{string(deployment.StateDeploying), deployment.PhaseShiftTraffic})
	})
	if err != nil {
		return deployment.Shifted{}, err
	}
	if len(out.Moved) > 0 {
		s.notify(groupType(), replicaType())
	}
	return out, nil
}

func (s *Store) shift(ctx context.Context, tx pgx.Tx, r sqlgen.TrafficTargetsRow) (bool, error) {
	plan, err := deployment.PlanTraffic(deployment.TrafficInput{
		Strategy: r.Strategy, Settings: r.StrategySettings, Weight: r.TrafficWeight,
		ReadyFor:    time.Duration(r.ReadySeconds * float64(time.Second)),
		SinceChange: time.Duration(r.ChangeSeconds * float64(time.Second)),
	})
	if err != nil {
		return false, fmt.Errorf("plan the traffic of %s: %w", r.ID, err)
	}
	if !plan.Changed && !plan.Switch {
		return false, nil
	}
	primary := r.PrimaryGroupID.UUID
	if plan.Changed {
		if err := s.q.SetGroupWeight(ctx, tx, sqlgen.SetGroupWeightParams{Weight: plan.Weight, ID: r.TargetGroupID}); err != nil {
			return false, fmt.Errorf("set the weight of the target replica group of %s: %w", r.ID, err)
		}
	}
	if r.PrimaryGroupID.Valid {
		rest := deployment.MaxTrafficWeight - plan.Weight
		if err := s.q.SetGroupWeight(ctx, tx, sqlgen.SetGroupWeightParams{Weight: rest, ID: primary}); err != nil {
			return false, fmt.Errorf("set the weight of the primary replica group of %s: %w", r.ID, err)
		}
	}
	if plan.Switch {
		if err := s.q.SwitchPrimaryGroup(ctx, tx, r.ID); err != nil {
			return false, fmt.Errorf("switch the primary replica group of %s: %w", r.ID, err)
		}
	}
	return true, nil
}

// RollbackCandidates returns at most limit rolling back deployments that still name a target
// replica group.
func (s *Store) RollbackCandidates(ctx context.Context, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error) {
	rows, err := s.rollbackScan(ctx, s.pool, candidates(nil, deploymentUUIDs(in.Skip), in.Backoff, in.Limit))
	if err != nil {
		return nil, fmt.Errorf("find the deployments to roll back the traffic of: %w", err)
	}
	out := make([]entity.DeploymentID, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out, nil
}

func (s *Store) rollbackScan(ctx context.Context, db sqlgen.DBTX, sc scan) ([]sqlgen.RollbackTargetsRow, error) {
	return s.q.RollbackTargets(ctx, db, sqlgen.RollbackTargetsParams{
		Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// RollbackTraffic gives the traffic back to the primary replica group of the rolling back
// deployments of ids and lets the target group end. It returns the ids it changed.
func (s *Store) RollbackTraffic(ctx context.Context, ids []entity.DeploymentID) ([]entity.DeploymentID, error) {
	var done []entity.DeploymentID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockDeploying(ctx, tx, sqlgen.LockDeployingParams{Ids: deploymentUUIDs(ids), State: string(deployment.StateRollingBack)})
		if err != nil {
			return fmt.Errorf("lock the deployments: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		rows, err := s.rollbackScan(ctx, tx, check(deploymentUUIDs(locked)))
		if err != nil {
			return fmt.Errorf("check the deployments to roll back the traffic of: %w", err)
		}
		for _, r := range rows {
			if err := s.rollback(ctx, tx, r); err != nil {
				return err
			}
			done = append(done, r.ID)
		}
		return s.recordCompletions(ctx, tx, deploymentRuntimes(done), phaseKey{string(deployment.StateRollingBack), deployment.PhaseRollbackTraffic})
	})
	if err != nil {
		return nil, err
	}
	if len(done) > 0 {
		s.notify(groupType(), replicaType())
	}
	return done, nil
}

func (s *Store) rollback(ctx context.Context, tx pgx.Tx, r sqlgen.RollbackTargetsRow) error {
	if r.PrimaryReplicaGroupID.Valid {
		if err := s.q.SetGroupWeight(ctx, tx, sqlgen.SetGroupWeightParams{Weight: deployment.MaxTrafficWeight, ID: r.PrimaryReplicaGroupID.UUID}); err != nil {
			return fmt.Errorf("give the traffic back to the primary replica group of %s: %w", r.ID, err)
		}
	}
	if r.TargetReplicaGroupID.Valid {
		if err := s.q.SetGroupWeight(ctx, tx, sqlgen.SetGroupWeightParams{Weight: 0, ID: r.TargetReplicaGroupID.UUID}); err != nil {
			return fmt.Errorf("take the traffic from the target replica group of %s: %w", r.ID, err)
		}
	}
	if err := s.q.DropTargetGroup(ctx, tx, r.ID); err != nil {
		return fmt.Errorf("drop the target replica group of %s: %w", r.ID, err)
	}
	return nil
}

// AutoScaleCandidates returns at most limit deployments in from with a rule that has cooled
// down and a current revision.
func (s *Store) AutoScaleCandidates(ctx context.Context, from deployment.State, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error) {
	ids, err := s.autoScaleScan(ctx, s.pool, from, candidates(nil, deploymentUUIDs(in.Skip), in.Backoff, in.Limit))
	if err != nil {
		return nil, fmt.Errorf("find the deployments to scale: %w", err)
	}
	return ids, nil
}

func (s *Store) autoScaleScan(ctx context.Context, db sqlgen.DBTX, from deployment.State, sc scan) ([]entity.DeploymentID, error) {
	return s.q.AutoScaleTargets(ctx, db, sqlgen.AutoScaleTargetsParams{
		FromState: string(from), Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// AutoScale evaluates the rules of the deployments of ids in from: the first rule that
// cooled down and changes the count is applied, with the time it triggered. A deployment with
// no metric value for any rule is left as it is. A rule whose metric cannot be read is skipped
// and the log has the cause. A deployment that no rule scaled and that had such a rule keeps
// its count and gets a failure row with the reason, so the Action tries it again after the
// backoff; the other deployments are scaled.
func (s *Store) AutoScale(ctx context.Context, from deployment.State, ids []entity.DeploymentID) (deployment.AutoScaled, error) {
	if s.collab.Metrics == nil {
		return deployment.AutoScaled{}, nil
	}
	plan, err := s.decideScale(ctx, ids)
	if err != nil {
		return deployment.AutoScaled{}, err
	}
	key := phaseKey{string(from), deployment.PhaseAutoScale}
	var out deployment.AutoScaled
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		out = deployment.AutoScaled{}
		for _, d := range plan.decisions {
			n, err := s.q.ApplyAutoScale(ctx, tx, sqlgen.ApplyAutoScaleParams{Replicas: d.next, ID: d.id, Expected: d.current})
			if err != nil {
				return fmt.Errorf("apply the replica count of %s: %w", d.id, err)
			}
			if n == 0 {
				continue
			}
			if err := s.q.TouchAutoScaleRule(ctx, tx, d.rule); err != nil {
				return fmt.Errorf("record the time the rule of %s triggered: %w", d.id, err)
			}
			out.Changed = append(out.Changed, d.id)
		}
		var c history.Changes
		for _, f := range plan.failed {
			c.Failures = append(c.Failures, failure(f.id.Runtime(), key, deployment.CodeMetricUnavailable, f.message))
			out.Failed = append(out.Failed, f.id)
		}
		if err := s.history.Record(ctx, tx, c); err != nil {
			return err
		}
		return s.recordCompletions(ctx, tx, deploymentRuntimes(withoutFailed(ids, out.Failed)), key)
	})
	if err != nil {
		return deployment.AutoScaled{}, err
	}
	if len(out.Changed) > 0 {
		s.notify(groupType())
	}
	return out, nil
}

// withoutFailed returns the ids that are not in failed.
func withoutFailed(ids, failed []entity.DeploymentID) []entity.DeploymentID {
	out := make([]entity.DeploymentID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(failed, id) {
			out = append(out, id)
		}
	}
	return out
}

// scaleDecision is the count the first rule that fires sets for a deployment.
type scaleDecision struct {
	id      entity.DeploymentID
	rule    uuid.UUID
	current int32
	next    int32
}

// scaleFailure is the reason the metric of a deployment could not be read. The message is
// written to the history, so it holds no address of the metric store.
type scaleFailure struct {
	id      entity.DeploymentID
	message string
}

// scalePlan is what the rules of some deployments decide: the counts to set and the
// deployments whose metric could not be read and that no rule scaled.
type scalePlan struct {
	decisions []scaleDecision
	failed    []scaleFailure
}

// metricReader reads the metric of the rules of one pass. After a failure of the metric store
// itself (MetricFailure.StoreDown) it does not call the store again: the rest of the pass fails with
// the same reason.
type metricReader struct {
	metrics Metrics
	presets map[entity.MetricPresetID]metricpreset.MetricPreset
	down    string
}

// value reads the metric of the rule. A rule whose preset is missing or does not serve a
// deployment fails whatever the state of the metric store; a failure of the metric store itself
// is kept for the rest of the pass.
func (m *metricReader) value(ctx context.Context, r sqlgen.AutoScaleRulesRow) deployment.MetricReading {
	preset, ok := m.presets[r.MetricPresetID]
	if !ok {
		slog.WarnContext(ctx, "auto scaling metric preset not found", "deployment_id", r.DeploymentID, "rule_id", r.ID, "preset_id", r.MetricPresetID)
		return deployment.MetricReading{Failure: &deployment.MetricFailure{Reason: "the metric preset of the rule does not exist"}}
	}
	if _, err := preset.ScopedAccess(metricpreset.Scope{Kind: metricpreset.ScopeDeployment, ID: r.DeploymentID.UUID()}); err != nil {
		slog.WarnContext(ctx, "auto scaling metric preset does not serve a deployment", "deployment_id", r.DeploymentID, "rule_id", r.ID, "preset_id", r.MetricPresetID, "error", err)
		reason := "the metric preset of the rule does not serve a deployment"
		if e, ok := err.(*errcode.Error); ok && e.Msg != "" {
			reason = e.Msg
		}
		return deployment.MetricReading{Failure: &deployment.MetricFailure{Reason: reason, Err: err}}
	}
	if m.down != "" {
		return deployment.MetricReading{Failure: &deployment.MetricFailure{Reason: m.down, StoreDown: true}}
	}
	reading := m.metrics.Value(ctx, preset, r.DeploymentID)
	if f := reading.Failure; f != nil {
		slog.WarnContext(ctx, "auto scaling metric not read", "deployment_id", r.DeploymentID, "rule_id", r.ID, "error", f.Err)
		if f.StoreDown {
			m.down = f.Reason
		}
	}
	return reading
}

// decideScale reads the metric of each cooled rule of a deployment in order until one changes
// the count. A rule whose metric cannot be read is skipped; a deployment that no rule scaled
// and that had such a rule is in the failures.
func (s *Store) decideScale(ctx context.Context, ids []entity.DeploymentID) (scalePlan, error) {
	all, err := s.q.AutoScaleRules(ctx, s.pool, deploymentUUIDs(ids))
	if err != nil {
		return scalePlan{}, fmt.Errorf("read the auto scaling rules: %w", err)
	}
	rules := make([]sqlgen.AutoScaleRulesRow, 0, len(all))
	for _, r := range all {
		if r.CooledDown {
			rules = append(rules, r)
		}
	}
	presets, err := s.metricPresets(ctx, rules)
	if err != nil {
		return scalePlan{}, err
	}
	reader := &metricReader{metrics: s.collab.Metrics, presets: presets}
	decided := make(map[entity.DeploymentID]struct{}, len(ids))
	reasons := make(map[entity.DeploymentID]string)
	var order []entity.DeploymentID
	var out scalePlan
	for _, r := range rules {
		if _, ok := decided[r.DeploymentID]; ok {
			continue
		}
		reading := reader.value(ctx, r)
		if reading.Failure != nil {
			if _, seen := reasons[r.DeploymentID]; !seen {
				reasons[r.DeploymentID] = reading.Failure.Reason
				order = append(order, r.DeploymentID)
			}
			continue
		}
		if !reading.Found {
			continue
		}
		next, changed := scaleRule(r).Decide(r.Replicas, reading.Value)
		if !changed {
			continue
		}
		decided[r.DeploymentID] = struct{}{}
		out.decisions = append(out.decisions, scaleDecision{id: r.DeploymentID, rule: r.ID, current: r.Replicas, next: next})
	}
	for _, id := range order {
		if _, ok := decided[id]; !ok {
			out.failed = append(out.failed, scaleFailure{id: id, message: reasons[id]})
		}
	}
	return out, nil
}

// metricPresets reads the presets the rules name.
func (s *Store) metricPresets(ctx context.Context, rules []sqlgen.AutoScaleRulesRow) (map[entity.MetricPresetID]metricpreset.MetricPreset, error) {
	ids := make([]uuid.UUID, 0, len(rules))
	for _, r := range rules {
		ids = append(ids, r.MetricPresetID.UUID())
	}
	rows, err := s.q.AutoScaleMetricPresets(ctx, s.pool, ids)
	if err != nil {
		return nil, fmt.Errorf("read the metric presets of the rules: %w", err)
	}
	out := make(map[entity.MetricPresetID]metricpreset.MetricPreset, len(rows))
	for _, r := range rows {
		p := metricpreset.MetricPreset{
			ID: r.ID, MetricName: r.MetricName, QueryTemplate: r.QueryTemplate,
			FilterLabels: r.FilterLabels, GroupLabels: r.GroupLabels,
		}
		if r.TargetType.Valid {
			t := metricpreset.TargetType(r.TargetType.String)
			p.TargetType = &t
		}
		if r.TimeWindow.Valid {
			p.TimeWindow = &r.TimeWindow.String
		}
		out[r.ID] = p
	}
	return out, nil
}

func scaleRule(r sqlgen.AutoScaleRulesRow) deployment.ScaleRule {
	rule := deployment.ScaleRule{
		ID: r.ID, MetricPresetID: r.MetricPresetID, StepSize: r.StepSize,
		MinReplicas: int4Pointer(r.MinReplicas), MaxReplicas: int4Pointer(r.MaxReplicas),
	}
	if r.HasMin {
		rule.MinThreshold = &r.MinThreshold
	}
	if r.HasMax {
		rule.MaxThreshold = &r.MaxThreshold
	}
	return rule
}

func int4Pointer(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

// RouteCandidates returns at most limit deployments whose route is not registered or changed
// after the last time it was put.
func (s *Store) RouteCandidates(ctx context.Context, from deployment.State, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error) {
	ids, err := s.routeScan(ctx, s.pool, from, candidates(nil, deploymentUUIDs(in.Skip), in.Backoff, in.Limit))
	if err != nil {
		return nil, fmt.Errorf("find the deployments to put the route of: %w", err)
	}
	return ids, nil
}

func (s *Store) routeScan(ctx context.Context, db sqlgen.DBTX, from deployment.State, sc scan) ([]entity.DeploymentID, error) {
	return s.q.RouteTargets(ctx, db, sqlgen.RouteTargetsParams{
		FromState: string(from), Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// PutRoutes registers the route of each deployment of ids as it is now, and records the
// address it returns. It returns the ids it put; one that is gone or ended is left out.
func (s *Store) PutRoutes(ctx context.Context, ids []entity.DeploymentID) ([]entity.DeploymentID, error) {
	if s.collab.Routes == nil {
		return nil, nil
	}
	read, err := s.readRoutes(ctx, ids)
	if err != nil {
		return nil, err
	}
	var put []entity.DeploymentID
	for _, r := range read.routes {
		url, err := s.collab.Routes.Put(ctx, r)
		if err != nil {
			return nil, fmt.Errorf("put the route of %s: %w", r.DeploymentID, err)
		}
		if err := s.markRoute(ctx, r.DeploymentID, url, read.at); err != nil {
			return nil, err
		}
		put = append(put, r.DeploymentID)
	}
	return put, nil
}

// routeRead is the routes of some deployments and the time they were read at.
type routeRead struct {
	routes []deployment.Route
	at     pgtype.Timestamptz
}

// readRoutes reads the routes of ids and the time of the read. Writes after the time make the
// route a candidate again.
func (s *Store) readRoutes(ctx context.Context, ids []entity.DeploymentID) (routeRead, error) {
	list := deploymentUUIDs(ids)
	deployments, err := s.routeDeployments(ctx, list)
	if err != nil {
		return routeRead{}, err
	}
	groups, err := s.q.RouteGroups(ctx, s.pool, list)
	if err != nil {
		return routeRead{}, fmt.Errorf("read the replica groups of the routes: %w", err)
	}
	replicas, err := s.q.RouteReplicas(ctx, s.pool, list)
	if err != nil {
		return routeRead{}, fmt.Errorf("read the replicas of the routes: %w", err)
	}
	revisions, err := s.routeRevisions(ctx, replicas)
	if err != nil {
		return routeRead{}, err
	}
	var snapshot pgtype.Timestamptz
	if len(deployments) > 0 {
		// The first read is the earliest.
		snapshot = deployments[0].Snapshot
	}
	chosen := make(map[entity.DeploymentID]*int32, len(deployments))
	for _, d := range deployments {
		chosen[d.ID] = int4Pointer(d.RoutePort)
	}
	byGroup := make(map[uuid.UUID][]deployment.RouteReplica)
	for _, r := range replicas {
		replica := deployment.RouteReplica{ReplicaID: replicaIDs([]uuid.UUID{r.ID})[0]}
		// A replica with no revision has no port that is known.
		if ports, ok := revisions[r.RevisionID.UUID]; r.RevisionID.Valid && ok {
			port, served := ports.RoutePort(chosen[r.DeploymentID])
			if !served {
				continue
			}
			replica.Port = port
		}
		byGroup[r.ReplicaGroupID] = append(byGroup[r.ReplicaGroupID], replica)
	}
	byDeployment := make(map[entity.DeploymentID][]deployment.RouteGroup)
	for _, g := range groups {
		byDeployment[g.DeploymentID] = append(byDeployment[g.DeploymentID], deployment.RouteGroup{
			ReplicaGroupID: groupIDs([]uuid.UUID{g.ID})[0], Weight: g.TrafficWeight, Replicas: byGroup[g.ID]})
	}
	out := make([]deployment.Route, 0, len(deployments))
	for _, d := range deployments {
		out = append(out, deployment.Route{DeploymentID: d.ID, OpenToPublic: d.OpenToPublic, Groups: byDeployment[d.ID]})
	}
	return routeRead{routes: out, at: snapshot}, nil
}

// routeDeployments reads the deployments of ids that have a route, in the order of the ids, one
// statement for each.
func (s *Store) routeDeployments(ctx context.Context, ids []uuid.UUID) ([]sqlgen.RouteDeploymentRow, error) {
	ordered := slices.Clone(ids)
	slices.SortFunc(ordered, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	out := make([]sqlgen.RouteDeploymentRow, 0, len(ordered))
	for _, id := range ordered {
		rows, err := s.q.RouteDeployment(ctx, s.pool, entity.NewID[entity.DeploymentKind](id))
		if err != nil {
			return nil, fmt.Errorf("read the deployments of the routes: %w", err)
		}
		out = append(out, rows...)
	}
	return out, nil
}

// routeRevisions reads the ports of the revisions of the replicas.
func (s *Store) routeRevisions(ctx context.Context, replicas []sqlgen.RouteReplicasRow) (map[uuid.UUID]deployment.RevisionPorts, error) {
	ids := make([]uuid.UUID, 0, len(replicas))
	for _, r := range replicas {
		if r.RevisionID.Valid && !slices.Contains(ids, r.RevisionID.UUID) {
			ids = append(ids, r.RevisionID.UUID)
		}
	}
	models, err := s.q.RouteRevisions(ctx, s.pool, ids)
	if err != nil {
		return nil, fmt.Errorf("read the revisions of the routes: %w", err)
	}
	ports, err := s.q.RouteRevisionPorts(ctx, s.pool, ids)
	if err != nil {
		return nil, fmt.Errorf("read the ports of the routes: %w", err)
	}
	out := make(map[uuid.UUID]deployment.RevisionPorts, len(models))
	for _, m := range models {
		out[m.ID] = deployment.RevisionPorts{NamesModel: m.NamesModel}
	}
	for _, p := range ports {
		r := out[p.DeploymentRevisionID]
		r.Ports = append(r.Ports, deployment.Port{Port: p.Port, Protocol: deployment.PortProtocol(p.Protocol)})
		out[p.DeploymentRevisionID] = r
	}
	return out, nil
}

// markRoute registers the route object of the deployment, sets its address and the time of
// the read the route was built from.
func (s *Store) markRoute(ctx context.Context, id entity.DeploymentID, url string, snapshot pgtype.Timestamptz) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		key := runtimeobject.ObjectKey{Kind: routeKind, ID: id.String()}
		if _, err := s.objects.Register(ctx, tx, key, id.Runtime()); err != nil {
			return fmt.Errorf("register the route of %s: %w", id, err)
		}
		if err := s.q.MarkRoutePut(ctx, tx, sqlgen.MarkRoutePutParams{ObservedAt: snapshot, Observed: []byte("{}"), ExternalID: id.String()}); err != nil {
			return fmt.Errorf("record the route of %s: %w", id, err)
		}
		if url == "" {
			return nil
		}
		if err := s.q.SetDeploymentURL(ctx, tx, sqlgen.SetDeploymentURLParams{Url: url, ID: id}); err != nil {
			return fmt.Errorf("set the address of %s: %w", id, err)
		}
		return nil
	})
}

// RouteRemovalCandidates returns at most limit terminating deployments that still have a
// route.
func (s *Store) RouteRemovalCandidates(ctx context.Context, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error) {
	ids, err := s.removalScan(ctx, s.pool, candidates(nil, deploymentUUIDs(in.Skip), in.Backoff, in.Limit))
	if err != nil {
		return nil, fmt.Errorf("find the deployments to remove the route of: %w", err)
	}
	return ids, nil
}

func (s *Store) removalScan(ctx context.Context, db sqlgen.DBTX, sc scan) ([]entity.DeploymentID, error) {
	return s.q.RouteRemovalTargets(ctx, db, sqlgen.RouteRemovalTargetsParams{
		Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// RemoveRoutes removes the route of each deployment of ids and its route object, so the
// finish of the termination can follow. It returns the ids it removed.
func (s *Store) RemoveRoutes(ctx context.Context, ids []entity.DeploymentID) ([]entity.DeploymentID, error) {
	if s.collab.Routes == nil {
		return nil, nil
	}
	var removed []entity.DeploymentID
	for _, id := range ids {
		if err := s.collab.Routes.Delete(ctx, id); err != nil {
			return nil, fmt.Errorf("delete the route of %s: %w", id, err)
		}
		removed = append(removed, id)
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := s.objects.PurgeTargets(ctx, tx, deploymentRuntimes(removed)); err != nil {
			return fmt.Errorf("delete the route objects: %w", err)
		}
		return s.recordCompletions(ctx, tx, deploymentRuntimes(removed), phaseKey{string(deployment.StateTerminating), deployment.PhaseDeleteRoute})
	})
	if err != nil {
		return nil, err
	}
	s.notify(deploymentType())
	return removed, nil
}
