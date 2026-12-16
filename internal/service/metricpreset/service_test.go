package metricpresetservice_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	"github.com/lablup/backend.ai/internal/service/metricpreset/metricpresettest"
)

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

func now() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }

// world is a service over a store of presets and a fake metric store.
type world struct {
	svc     *metricpresetservice.Service
	store   *metricpresettest.Store
	metrics *metricpresettest.Fake
}

func newWorld(t *testing.T, presets ...metricpreset.MetricPreset) *world {
	t.Helper()
	return newWorldWith(t, &metricpresettest.Store{Presets: map[entity.MetricPresetID]metricpreset.MetricPreset{}}, presets...)
}

func newWorldWith(t *testing.T, store *metricpresettest.Store, presets ...metricpreset.MetricPreset) *world {
	t.Helper()
	if store.Presets == nil {
		store.Presets = map[entity.MetricPresetID]metricpreset.MetricPreset{}
	}
	for _, p := range presets {
		store.Presets[p.ID] = p
	}
	metrics := &metricpresettest.Fake{Result: metricpreset.Result{Status: "success", ResultType: "vector"}}
	svc, err := metricpresetservice.New(metricpresetservice.Deps{Store: store, Metrics: metrics}, metricpresetservice.Options{Clock: fixedClock(now())})
	if err != nil {
		t.Fatal(err)
	}
	return &world{svc: svc, store: store, metrics: metrics}
}

func preset(target *metricpreset.TargetType, template string) metricpreset.MetricPreset {
	return metricpreset.MetricPreset{
		ID: entity.NewID[entity.MetricPresetKind](uuid.Must(uuid.NewV7())), Name: "p", MetricName: "m", QueryTemplate: template,
		TargetType: target, FilterLabels: []string{}, GroupLabels: []string{},
	}
}

func target(t metricpreset.TargetType) *metricpreset.TargetType { return &t }

func scope(kind metricpreset.ScopeKind) metricpreset.Scope {
	return metricpreset.Scope{Kind: kind, ID: uuid.Must(uuid.NewV7())}
}

func wantKind(t *testing.T, err error, k errcode.Kind) {
	t.Helper()
	if got, ok := errcode.KindOf(err); !ok || got != k {
		t.Fatalf("err = %v, want %s", err, k)
	}
}

func onlyCall(t *testing.T, w *world) metricpresettest.Call {
	t.Helper()
	calls := w.metrics.Calls()
	if len(calls) != 1 {
		t.Fatalf("calls = %+v, want one", calls)
	}
	return calls[0]
}

// A project the user may read gets the series of that project only: the label of the project is
// in the condition of every selector the store gets.
func TestScopedExecuteOfAProject(t *testing.T) {
	p := preset(target(metricpreset.TargetSession), `sum(rate(m{${{labels}}}[${{window}}]))`)
	w := newWorld(t, p)
	project := scope(metricpreset.ScopeProject)
	if _, err := w.svc.ScopedExecute(t.Context(), p.ID, project, metricpreset.ExecuteInput{}); err != nil {
		t.Fatal(err)
	}
	c := onlyCall(t, w)
	if !strings.Contains(c.Expr, `backendai_project_id="`+project.ID.String()+`"`) || !c.At.Equal(now()) || c.Range != nil {
		t.Errorf("call = %+v", c)
	}
	got := w.store.Authorized()
	if len(got) != 1 {
		t.Fatalf("decisions = %+v", got)
	}
	sr, ok := got[0].Requirement.(rbac.ScopeRequirement)
	if !ok || sr.Op.EntityType != metricpreset.SessionMetricType || sr.Op.Permission != rbac.PermissionRead || sr.Scopes[0] != project.Runtime() {
		t.Errorf("requirement = %+v, want the READ of session_metric in the project", got[0].Requirement)
	}
}

func TestScopedExecuteIsRefusedBeforeTheMetricStore(t *testing.T) {
	p := preset(target(metricpreset.TargetSession), `up{${{labels}}}`)
	w := newWorldWith(t, &metricpresettest.Store{Refuse: errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.Forbidden)}, p)
	_, err := w.svc.ScopedExecute(t.Context(), p.ID, scope(metricpreset.ScopeProject), metricpreset.ExecuteInput{})
	wantKind(t, err, errcode.Forbidden)
	if calls := w.metrics.Calls(); len(calls) != 0 {
		t.Errorf("the metric store got %+v after a refusal", calls)
	}
}

// A template that leaves `${{labels}}` out of a selector does not read the series of another
// project: the label is added to the parsed selectors.
func TestAPartOfTheTemplateWithoutLabelsIsRestricted(t *testing.T) {
	p := preset(target(metricpreset.TargetSession), `sum(a{${{labels}}}) / sum(b) + sum(c{x="1"})`)
	w := newWorld(t, p)
	project := scope(metricpreset.ScopeProject)
	if _, err := w.svc.ScopedExecute(t.Context(), p.ID, project, metricpreset.ExecuteInput{}); err != nil {
		t.Fatal(err)
	}
	want := `backendai_project_id="` + project.ID.String() + `"`
	if n := strings.Count(onlyCall(t, w).Expr, want); n != 3 {
		t.Errorf("the condition is in %d selectors, want 3: %s", n, onlyCall(t, w).Expr)
	}
}

// A session shared to the user is read by its id: the gate is the READ of the session, and the
// series are those of the session.
func TestScopedExecuteOfASharedSession(t *testing.T) {
	p := preset(target(metricpreset.TargetSession), `up{${{labels}}}`)
	w := newWorld(t, p)
	session := scope(metricpreset.ScopeSession)
	if _, err := w.svc.ScopedExecute(t.Context(), p.ID, session, metricpreset.ExecuteInput{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(onlyCall(t, w).Expr, `backendai_session_id="`+session.ID.String()+`"`) {
		t.Errorf("expr = %s", onlyCall(t, w).Expr)
	}
	sessionType := entity.SessionKind{}.Type()
	sr, ok := w.store.Authorized()[0].Requirement.(rbac.SingleRequirement)
	if !ok || sr.Op.EntityType != sessionType || sr.ID != session.Runtime() {
		t.Errorf("requirement = %+v, want the READ of the session", w.store.Authorized()[0].Requirement)
	}
}

// A preset with no target type is read only over the whole system.
func TestAPresetWithNoTargetIsBadRequestForAScopeAndRunsForTheAdmin(t *testing.T) {
	p := preset(nil, `pg_up{${{labels}}}`)
	w := newWorld(t, p)
	_, err := w.svc.ScopedExecute(t.Context(), p.ID, scope(metricpreset.ScopeProject), metricpreset.ExecuteInput{})
	wantKind(t, err, errcode.InvalidInput)
	if len(w.store.Authorized()) != 0 || len(w.metrics.Calls()) != 0 {
		t.Errorf("a refused combination reached the gate or the metric store")
	}
	if _, err := w.svc.AdminExecute(t.Context(), p.ID, metricpreset.ExecuteInput{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(onlyCall(t, w).Expr, `backendai_session_id=""`) {
		t.Errorf("expr = %s", onlyCall(t, w).Expr)
	}
}

// roleStore is a store of a project admin: it holds the READ of agent_metric in the scope of the
// resource group its project is linked to, and nothing global.
type roleStore struct {
	*metricpresettest.Store
}

func (s roleStore) Authorize(ctx context.Context, p metricpreset.MetricPreset, a metricpreset.Access) error {
	if err := s.Store.Authorize(ctx, p, a); err != nil {
		return err
	}
	if sr, ok := a.Requirement.(rbac.ScopeRequirement); ok && sr.Op.EntityType == metricpreset.AgentMetricType {
		return nil
	}
	return errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.Forbidden)
}

func TestAProjectAdminReadsTheNodeMetricsOfTheResourceGroupNotItsSessions(t *testing.T) {
	sessions := preset(target(metricpreset.TargetSession), `up{${{labels}}}`)
	nodes := preset(target(metricpreset.TargetAgent), `node_cpu{${{labels}}}`)
	store := &metricpresettest.Store{}
	w := newWorldWith(t, store, sessions, nodes)
	svc, err := metricpresetservice.New(metricpresetservice.Deps{Store: roleStore{store}, Metrics: w.metrics}, metricpresetservice.Options{Clock: fixedClock(now())})
	if err != nil {
		t.Fatal(err)
	}
	group := scope(metricpreset.ScopeResourceGroup)
	_, err = svc.ScopedExecute(t.Context(), sessions.ID, group, metricpreset.ExecuteInput{})
	wantKind(t, err, errcode.Forbidden)
	if len(w.metrics.Calls()) != 0 {
		t.Fatal("the sessions of the resource group were read")
	}
	if _, err := svc.ScopedExecute(t.Context(), nodes.ID, group, metricpreset.ExecuteInput{}); err != nil {
		t.Fatalf("the node metrics of the resource group: %v", err)
	}
	if got := len(w.metrics.Calls()); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

// A container that exports a metric of a node metric's name has a session, so the read of a node
// metric asks for no session.
func TestANodeMetricIsReadWithNoSession(t *testing.T) {
	p := preset(target(metricpreset.TargetAgent), `node_cpu_seconds_total{${{labels}}}`)
	w := newWorld(t, p)
	agent := scope(metricpreset.ScopeAgent)
	if _, err := w.svc.ScopedExecute(t.Context(), p.ID, agent, metricpreset.ExecuteInput{}); err != nil {
		t.Fatal(err)
	}
	expr := onlyCall(t, w).Expr
	for _, want := range []string{`backendai_agent_id="` + agent.ID.String() + `"`, `backendai_session_id=""`} {
		if !strings.Contains(expr, want) {
			t.Errorf("expr = %s, want %s", expr, want)
		}
	}
}

func TestARangeRunCallsTheRange(t *testing.T) {
	p := preset(target(metricpreset.TargetSession), `up{${{labels}}}`)
	w := newWorld(t, p)
	r := &metricpreset.TimeRange{Start: now().Add(-time.Hour), End: now(), Step: "60s"}
	if _, err := w.svc.ScopedExecute(t.Context(), p.ID, scope(metricpreset.ScopeUser), metricpreset.ExecuteInput{TimeRange: r}); err != nil {
		t.Fatal(err)
	}
	if c := onlyCall(t, w); c.Range == nil || *c.Range != *r {
		t.Errorf("call = %+v", c)
	}
}

func TestExecuteOfAPresetThatDoesNotExistIsNotFound(t *testing.T) {
	w := newWorld(t)
	id := entity.NewID[entity.MetricPresetKind](uuid.Must(uuid.NewV7()))
	_, err := w.svc.ScopedExecute(t.Context(), id, scope(metricpreset.ScopeUser), metricpreset.ExecuteInput{})
	wantKind(t, err, errcode.NotFound)
	_, err = w.svc.AdminExecute(t.Context(), id, metricpreset.ExecuteInput{})
	wantKind(t, err, errcode.NotFound)
}

// The auto scaling of a deployment runs the preset of its rule for the deployment, with no user.
func TestRunForDeployment(t *testing.T) {
	p := preset(target(metricpreset.TargetSession), `avg(backendai_container_utilization{${{labels}},container_metric_name="cuda_util"})`)
	agent := preset(target(metricpreset.TargetAgent), `up{${{labels}}}`)
	w := newWorld(t, p, agent)
	dep := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	if _, err := w.svc.RunForDeployment(t.Context(), p.ID, dep, metricpreset.ExecuteInput{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(onlyCall(t, w).Expr, `backendai_deployment_id="`+dep.String()+`"`) {
		t.Errorf("expr = %s", onlyCall(t, w).Expr)
	}
	if len(w.store.Authorized()) != 0 {
		t.Errorf("a run no user starts was decided: %+v", w.store.Authorized())
	}
	_, err := w.svc.RunForDeployment(t.Context(), agent.ID, dep, metricpreset.ExecuteInput{})
	wantKind(t, err, errcode.InvalidInput)
}

func TestAdminPreview(t *testing.T) {
	w := newWorld(t)
	in := metricpreset.PreviewInput{QueryTemplate: `up{${{labels}}}`}
	if _, err := w.svc.AdminPreview(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if w.store.Previews() != 1 || len(w.metrics.Calls()) != 1 {
		t.Errorf("previews = %d, calls = %d", w.store.Previews(), len(w.metrics.Calls()))
	}
	_, err := w.svc.AdminPreview(t.Context(), metricpreset.PreviewInput{QueryTemplate: `up{{labels}}`})
	wantKind(t, err, errcode.InvalidInput)
	refused := newWorldWith(t, &metricpresettest.Store{Refuse: errcode.NewEntity(metricpreset.Type(), errcode.Create, errcode.Forbidden)})
	_, err = refused.svc.AdminPreview(t.Context(), in)
	wantKind(t, err, errcode.Forbidden)
	if len(refused.metrics.Calls()) != 0 {
		t.Error("a refused preview reached the metric store")
	}
}

func TestAQueryThatDoesNotParseIsNotSent(t *testing.T) {
	p := preset(target(metricpreset.TargetSession), `sum(rate(m{${{labels}}}[${{window}}])`)
	w := newWorld(t, p)
	_, err := w.svc.ScopedExecute(t.Context(), p.ID, scope(metricpreset.ScopeProject), metricpreset.ExecuteInput{})
	wantKind(t, err, errcode.InvalidInput)
	if len(w.metrics.Calls()) != 0 {
		t.Error("a query that does not parse was sent")
	}
}

func TestAFailureOfTheMetricStoreIsAnError(t *testing.T) {
	p := preset(target(metricpreset.TargetSession), `up{${{labels}}}`)
	w := newWorld(t, p)
	w.metrics.Err = errors.New("connection refused")
	_, err := w.svc.ScopedExecute(t.Context(), p.ID, scope(metricpreset.ScopeProject), metricpreset.ExecuteInput{})
	if err == nil {
		t.Fatal("a failure of the metric store was lost")
	}
}

func TestUnconfiguredIsAnErrorThatSaysSo(t *testing.T) {
	p := preset(target(metricpreset.TargetSession), `up{${{labels}}}`)
	store := &metricpresettest.Store{Presets: map[entity.MetricPresetID]metricpreset.MetricPreset{p.ID: p}}
	svc, err := metricpresetservice.New(metricpresetservice.Deps{Store: store, Metrics: metricpresetservice.Unconfigured{}}, metricpresetservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.ScopedExecute(t.Context(), p.ID, scope(metricpreset.ScopeProject), metricpreset.ExecuteInput{})
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewNeedsItsObjects(t *testing.T) {
	if _, err := metricpresetservice.New(metricpresetservice.Deps{Metrics: &metricpresettest.Fake{}}, metricpresetservice.Options{}); err == nil {
		t.Error("no store was accepted")
	}
	if _, err := metricpresetservice.New(metricpresetservice.Deps{Store: &metricpresettest.Store{}}, metricpresetservice.Options{}); err == nil {
		t.Error("no metric store was accepted")
	}
}
