package deploymentstore

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// sessionMetricTarget is the target type of the metric presets an auto scaling rule may name.
const sessionMetricTarget = "session"

func ruleColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DeploymentAutoScalingRulesID, schema.DeploymentAutoScalingRulesDeploymentID,
		schema.DeploymentAutoScalingRulesMinThreshold, schema.DeploymentAutoScalingRulesMaxThreshold,
		schema.DeploymentAutoScalingRulesStepSize, schema.DeploymentAutoScalingRulesCooldownSeconds,
		schema.DeploymentAutoScalingRulesMinReplicas, schema.DeploymentAutoScalingRulesMaxReplicas,
		schema.DeploymentAutoScalingRulesMetricPresetID, schema.DeploymentAutoScalingRulesCreatedAt,
		schema.DeploymentAutoScalingRulesUpdatedAt, schema.DeploymentAutoScalingRulesLastTriggeredAt,
	}
}

type ruleScanner struct{}

func (ruleScanner) Scan(r search.Row) (deployment.AutoScalingRule, error) {
	var v deployment.AutoScalingRule
	var id uuid.UUID
	var minT, maxT pgtype.Numeric
	if err := r.Scan(&id, &v.DeploymentID, &minT, &maxT, &v.StepSize, &v.CooldownSeconds, &v.MinReplicas, &v.MaxReplicas,
		&v.MetricPresetID, &v.CreatedAt, &v.UpdatedAt, &v.LastTriggeredAt); err != nil {
		return deployment.AutoScalingRule{}, err
	}
	v.ID = entity.NewFieldID[deployment.AutoScalingRuleKind](id)
	v.MinThreshold, v.MaxThreshold = numericText(minT), numericText(maxT)
	return v, nil
}

// numericText is the text of a numeric, nil for NULL.
func numericText(n pgtype.Numeric) *string {
	if !n.Valid {
		return nil
	}
	b, err := n.MarshalJSON()
	if err != nil {
		return nil
	}
	s := strings.Trim(string(b), `"`)
	return &s
}

func numericOf(s *string) (pgtype.Numeric, error) {
	var n pgtype.Numeric
	if s == nil {
		return n, nil
	}
	err := n.Scan(*s)
	return n, err
}

func int4Of(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}

func int4Ptr(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

func (s *Store) initRules() error {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.DeploymentAutoScalingRules, Entity: deployment.Type(), ID: schema.DeploymentAutoScalingRulesID,
		CreatedAt: schema.DeploymentAutoScalingRulesCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{deployment.Type(): schema.DeploymentAutoScalingRulesDeploymentID},
	})
	if err != nil {
		return err
	}
	s.ruleSpec = spec
	s.ruleSearch = searchOf[deployment.AutoScalingRule]{searcher: search.New(spec, ruleScanner{})}
	s.ruleOrders = search.OrderMap[deployment.RuleOrder]{
		deployment.OrderRuleCreatedAt: search.Col(schema.DeploymentAutoScalingRulesCreatedAt),
		deployment.OrderRuleUpdatedAt: search.Col(schema.DeploymentAutoScalingRulesUpdatedAt),
	}
	return nil
}

func ruleCond(f deployment.RuleFilter) search.Cond {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, uuidFilterCond(schema.DeploymentAutoScalingRulesID, *f.ID, plainUUID, false))
	}
	if f.MetricPresetID != nil {
		cs = append(cs, uuidFilterCond(schema.DeploymentAutoScalingRulesMetricPresetID, *f.MetricPresetID, entity.NewID[entity.MetricPresetKind], false))
	}
	if f.StepSize != nil {
		cs = append(cs, search.Int(schema.DeploymentAutoScalingRulesStepSize, *f.StepSize))
	}
	if f.CooldownSeconds != nil {
		cs = append(cs, search.Int(schema.DeploymentAutoScalingRulesCooldownSeconds, *f.CooldownSeconds))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentAutoScalingRulesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentAutoScalingRulesUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// SearchRules searches the auto scaling rules of one deployment, with the READ of it.
func (s *Store) SearchRules(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.RuleFilter, deployment.RuleOrder]) (query.Result[deployment.AutoScalingRule], error) {
	order, err := search.Resolve(s.ruleSpec, s.ruleOrders, in.Order)
	if err != nil {
		return query.Result[deployment.AutoScalingRule]{}, err
	}
	q := search.Query{Where: ruleCond(in.Filter), Order: order, Page: in.Page, Skip: in.Skip, Columns: ruleColumns()}
	run := s.ruleSearch.scoped(toRuntime(id), q)
	return pipeline.Read(ctx, s.std.Pipeline, childRead[deployment.AutoScalingRule]{req: rbac.SingleRequirement{Op: deployment.SearchRulesOperation(), ID: id.Runtime()}, run: run})
}

// checkPreset checks that the metric preset exists and is a session metric.
func (s *Store) checkPreset(ctx context.Context, tx pgx.Tx, op errcode.Operation, id entity.MetricPresetID) error {
	target, found, err := db.Optional(s.q.PreparedRule(ctx, tx, id))
	switch {
	case err != nil:
		return db.TranslateError(err, deployment.Type(), op)
	case !found:
		return invalidChild(op, "the metric preset does not exist")
	case !target.Valid || target.String != sessionMetricTarget:
		return invalidChild(op, "the metric preset of a rule is a session metric")
	}
	return nil
}

// CreateRule makes an auto scaling rule of a deployment, with the UPDATE of it. The metric
// preset is a session metric. The rule is only stored: the scaling is not run here. The READ of
// the metric preset is not checked: a metric preset is public to every signed-in user.
func (s *Store) CreateRule(ctx context.Context, id entity.DeploymentID, in deployment.RuleInput) (deployment.AutoScalingRule, error) {
	if err := in.Validate(errcode.Create); err != nil {
		return deployment.AutoScalingRule{}, err
	}
	return pipeline.Write(ctx, s.std.Pipeline, ruleCreate{s: s, id: id, in: in})
}

type ruleCreate struct {
	s  *Store
	id entity.DeploymentID
	in deployment.RuleInput
}

func (w ruleCreate) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.CreateRuleOperation(), ID: w.id.Runtime()}
}

func (w ruleCreate) AuditTargets(deployment.AutoScalingRule) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

func (w ruleCreate) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.AutoScalingRule, error) {
	typ, op, s := deployment.Type(), errcode.Create, w.s
	updatable, found, err := db.Optional(s.q.DeploymentIsUpdatable(ctx, tx, w.id))
	switch {
	case err != nil:
		return deployment.AutoScalingRule{}, db.TranslateError(err, typ, op)
	case !found:
		return deployment.AutoScalingRule{}, deployment.NotFound(op)
	case !updatable:
		return deployment.AutoScalingRule{}, deployment.Conflict(op, "the termination of the deployment is requested")
	}
	if err := s.checkPreset(ctx, tx, op, w.in.MetricPresetID); err != nil {
		return deployment.AutoScalingRule{}, err
	}
	minT, err := numericOf(w.in.MinThreshold)
	if err != nil {
		return deployment.AutoScalingRule{}, invalidChild(op, "a threshold is a number")
	}
	maxT, err := numericOf(w.in.MaxThreshold)
	if err != nil {
		return deployment.AutoScalingRule{}, invalidChild(op, "a threshold is a number")
	}
	id, err := s.q.InsertAutoScalingRule(ctx, tx, sqlgen.InsertAutoScalingRuleParams{
		DeploymentID: w.id, MetricPresetID: w.in.MetricPresetID, StepSize: w.in.StepSize, CooldownSeconds: w.in.CooldownSeconds,
		MinThreshold: minT, MaxThreshold: maxT, MinReplicas: int4Of(w.in.MinReplicas), MaxReplicas: int4Of(w.in.MaxReplicas),
	})
	if err != nil {
		return deployment.AutoScalingRule{}, db.TranslateError(err, typ, op)
	}
	got, err := s.q.GetAutoScalingRule(ctx, tx, id)
	if err != nil {
		return deployment.AutoScalingRule{}, db.TranslateError(err, typ, op)
	}
	return toRule(got), nil
}

func toRule(row sqlgen.GetAutoScalingRuleRow) deployment.AutoScalingRule {
	r := deployment.AutoScalingRule{
		ID: entity.NewFieldID[deployment.AutoScalingRuleKind](row.ID), DeploymentID: row.DeploymentID,
		MinThreshold: numericText(row.MinThreshold), MaxThreshold: numericText(row.MaxThreshold),
		StepSize: row.StepSize, CooldownSeconds: row.CooldownSeconds, MinReplicas: int4Ptr(row.MinReplicas), MaxReplicas: int4Ptr(row.MaxReplicas),
		MetricPresetID: row.MetricPresetID, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
	}
	if row.LastTriggeredAt.Valid {
		r.LastTriggeredAt = &row.LastTriggeredAt.Time
	}
	return r
}

// ruleOwners returns the deployment of each rule, in item order; a rule that does not exist
// has the zero id.
func (s *Store) ruleOwners(ctx context.Context, tx pgx.Tx, items []deployment.AutoScalingRuleID, op errcode.Operation) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(items))
	for i, id := range items {
		ids[i] = id.UUID()
	}
	rows, err := s.q.AutoScalingRuleOwners(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), op)
	}
	by := make(map[uuid.UUID]entity.DeploymentID, len(rows))
	for _, r := range rows {
		by[r.ID] = r.DeploymentID
	}
	out := make([]entity.RuntimeID, len(items))
	for i, id := range ids {
		if d, ok := by[id]; ok {
			out[i] = d.Runtime()
		}
	}
	return out, nil
}

// updateRule applies an update to a locked rule.
func (s *Store) updateRule(ctx context.Context, tx pgx.Tx, id deployment.AutoScalingRuleID, in deployment.RuleUpdate) (deployment.AutoScalingRule, error) {
	typ, op := deployment.Type(), errcode.Update
	row, found, err := db.Optional(s.q.LockAutoScalingRule(ctx, tx, id.UUID()))
	switch {
	case err != nil:
		return deployment.AutoScalingRule{}, db.TranslateError(err, typ, op)
	case !found:
		return deployment.AutoScalingRule{}, deployment.NotFound(op)
	}
	cur := toRule(sqlgen.GetAutoScalingRuleRow(row))
	next, err := in.Apply(cur)
	if err != nil {
		return deployment.AutoScalingRule{}, err
	}
	if next.MetricPresetID != cur.MetricPresetID {
		if err := s.checkPreset(ctx, tx, op, next.MetricPresetID); err != nil {
			return deployment.AutoScalingRule{}, err
		}
	}
	minT, err := numericOf(next.MinThreshold)
	if err != nil {
		return deployment.AutoScalingRule{}, invalidChild(op, "a threshold is a number")
	}
	maxT, err := numericOf(next.MaxThreshold)
	if err != nil {
		return deployment.AutoScalingRule{}, invalidChild(op, "a threshold is a number")
	}
	err = s.q.UpdateAutoScalingRule(ctx, tx, sqlgen.UpdateAutoScalingRuleParams{
		ID: id.UUID(), MetricPresetID: next.MetricPresetID, StepSize: next.StepSize, CooldownSeconds: next.CooldownSeconds,
		MinThreshold: minT, MaxThreshold: maxT, MinReplicas: int4Of(next.MinReplicas), MaxReplicas: int4Of(next.MaxReplicas),
	})
	if err != nil {
		return deployment.AutoScalingRule{}, db.TranslateError(err, typ, op)
	}
	got, err := s.q.GetAutoScalingRule(ctx, tx, id.UUID())
	if err != nil {
		return deployment.AutoScalingRule{}, db.TranslateError(err, typ, op)
	}
	return toRule(got), nil
}

// purgeRule removes a rule. Removing the last rule of a deployment returns its replica count to
// the one the user set.
func (s *Store) purgeRule(ctx context.Context, tx pgx.Tx, id deployment.AutoScalingRuleID, woke *bool) (deployment.AutoScalingRule, error) {
	typ, op := deployment.Type(), errcode.Purge
	row, err := s.q.DeleteAutoScalingRule(ctx, tx, id.UUID())
	if err != nil {
		return deployment.AutoScalingRule{}, db.TranslateError(err, typ, op)
	}
	cleared, err := s.q.ClearDesiredReplicaCountWithoutRules(ctx, tx, row.DeploymentID)
	if err != nil {
		return deployment.AutoScalingRule{}, db.TranslateError(err, typ, op)
	}
	// The worker reads the desired count: it is woken when the purge cleared it.
	*woke = *woke || cleared > 0
	return toRule(sqlgen.GetAutoScalingRuleRow(row)), nil
}

// UpdateRule changes an auto scaling rule, with the UPDATE of its deployment.
func (s *Store) UpdateRule(ctx context.Context, id deployment.AutoScalingRuleID, in deployment.RuleUpdate) (deployment.AutoScalingRule, error) {
	return pipeline.Write(ctx, s.std.Pipeline, ruleWrite{s: s, id: id, update: &in})
}

// PurgeRule removes an auto scaling rule, with the HARD_DELETE of its deployment.
func (s *Store) PurgeRule(ctx context.Context, id deployment.AutoScalingRuleID) (deployment.AutoScalingRule, error) {
	var woke bool
	r, err := pipeline.Write(ctx, s.std.Pipeline, ruleWrite{s: s, id: id, woke: &woke})
	if err == nil && woke {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return r, err
}

// ruleWrite is the write of UpdateRule (update set) and PurgeRule.
type ruleWrite struct {
	s      *Store
	id     deployment.AutoScalingRuleID
	update *deployment.RuleUpdate
	woke   *bool
}

func (w ruleWrite) op() errcode.Operation {
	if w.update != nil {
		return errcode.Update
	}
	return errcode.Purge
}

func (w ruleWrite) Requirement() rbac.Requirement {
	if w.update != nil {
		return rbac.FieldOwnerRequirement{Op: deployment.UpdateRuleOperation()}
	}
	return rbac.FieldOwnerRequirement{Op: deployment.PurgeRuleOperation()}
}

func (w ruleWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := w.s.ruleOwners(ctx, tx, []deployment.AutoScalingRuleID{w.id}, w.op())
	if err != nil {
		return nil, err
	}
	if owners[0] == (entity.RuntimeID{}) {
		return nil, deployment.NotFound(w.op())
	}
	return owners, nil
}

func (ruleWrite) AuditTargets(r deployment.AutoScalingRule) []entity.RuntimeID {
	return []entity.RuntimeID{r.DeploymentID.Runtime()}
}

func (w ruleWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.AutoScalingRule, error) {
	if w.update != nil {
		return w.s.updateRule(ctx, tx, w.id, *w.update)
	}
	return w.s.purgeRule(ctx, tx, w.id, w.woke)
}

// PartialBulkUpdateRule changes the rules, each answered for on its own.
func (s *Store) PartialBulkUpdateRule(ctx context.Context, items []deployment.RuleUpdateItem) (query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule], error) {
	if len(items) > deployment.MaxBulkItems {
		return query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule]{}, invalidChild(errcode.Update, "a bulk operation takes at most 100 items")
	}
	ids := make([]deployment.AutoScalingRuleID, len(items))
	by := make(map[deployment.AutoScalingRuleID]deployment.RuleUpdate, len(items))
	for i, it := range items {
		ids[i], by[it.ID] = it.ID, it.Input
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, ruleBulk{s: s, ids: ids, updates: by})
}

// PartialBulkPurgeRule removes the rules, each answered for on its own.
func (s *Store) PartialBulkPurgeRule(ctx context.Context, ids []deployment.AutoScalingRuleID) (query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule], error) {
	if len(ids) > deployment.MaxBulkItems {
		return query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule]{}, invalidChild(errcode.Purge, "a bulk operation takes at most 100 items")
	}
	var woke bool
	res, err := pipeline.WriteBulk(ctx, s.std.Pipeline, ruleBulk{s: s, ids: ids, woke: &woke})
	if err == nil && woke {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return res, err
}

// ruleBulk is the bulk write of the update (updates set) and the purge of rules.
type ruleBulk struct {
	s       *Store
	ids     []deployment.AutoScalingRuleID
	updates map[deployment.AutoScalingRuleID]deployment.RuleUpdate
	woke    *bool
}

func (w ruleBulk) Requirement() rbac.BulkRequirement {
	if w.updates != nil {
		return rbac.BulkRequirement{Op: deployment.PartialBulkUpdateRuleOperation(), Kind: rbac.BulkFieldOwners}
	}
	return rbac.BulkRequirement{Op: deployment.PartialBulkPurgeRuleOperation(), Kind: rbac.BulkFieldOwners}
}

func (w ruleBulk) Items() []deployment.AutoScalingRuleID { return w.ids }

func (ruleBulk) Targets(deployment.AutoScalingRuleID) []entity.RuntimeID { return nil }

func (w ruleBulk) FieldOwners(ctx context.Context, tx pgx.Tx, items []deployment.AutoScalingRuleID) ([]entity.RuntimeID, error) {
	op := errcode.Purge
	if w.updates != nil {
		op = errcode.Update
	}
	return w.s.ruleOwners(ctx, tx, items, op)
}

func (w ruleBulk) Write(ctx context.Context, tx pgx.Tx, id deployment.AutoScalingRuleID) (deployment.AutoScalingRule, error) {
	if w.updates != nil {
		return w.s.updateRule(ctx, tx, id, w.updates[id])
	}
	return w.s.purgeRule(ctx, tx, id, w.woke)
}
