package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	devicemodeldomain "github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	"github.com/lablup/backend.ai/internal/store/api/devicemodel/devicemodelstoretest"
	ingressaccesstokenstore "github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workerdeploymentgroup "github.com/lablup/backend.ai/internal/store/worker/deploymentgroup"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	deploymentgroupmachine "github.com/lablup/backend.ai/internal/worker/machines/deploymentgroup"
)

// storeDeploymentEnv is the deployment store of the API server with the rows its deployments
// belong to.
type storeDeploymentEnv struct {
	*deploymentstoretest.World
	store   *deploymentstore.Store
	admin   context.Context
	project uuid.UUID
}

func newStoreDeploymentEnv(t *testing.T) *storeDeploymentEnv {
	t.Helper()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	user := seed.NewUser(t, pool, seed.User{Domain: domain})
	e := &storeDeploymentEnv{World: &deploymentstoretest.World{Pool: pool}, store: deploymentstoretest.New(t, pool)}
	e.project = seed.NewProject(t, pool, seed.Project{Domain: domain}).UUID()
	deploymentstoretest.AllowDefaultIngressGatewayGroups(t, pool, domain.UUID(), e.project)
	profile := e.scan(t, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	e.Project = e.project
	e.Group = e.scan(t, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	e.Variant = e.scan(t, `INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv', '{}') RETURNING id`)
	r := requestctx.WithRequestID(context.Background(), "request-1")
	r = requestctx.WithClientIP(r, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	e.admin = requestctx.WithActor(r, requestctx.UserActor(u, u))
	return e
}

func (e *storeDeploymentEnv) createGroup(t *testing.T, in deployment.CreateDeploymentGroupInput, files map[string]deployment.ModelFile) deployment.DeploymentGroup {
	t.Helper()
	got, err := e.store.CreateDeploymentGroup(e.admin, in, files)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (e *storeDeploymentEnv) scan(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.Pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (e *storeDeploymentEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.Pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *storeDeploymentEnv) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.Pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// rowsOf names the rows of table that belong to id by the column owner; ignored are the columns
// left out of them besides the ids and the times.
type rowsOf struct {
	table, owner string
	id           any
	ignored      []string
}

// wholeRows returns every column of the rows, without the ids and the
// times, so a column the standalone creation comes to write and the spec does not
// hold fails the comparison.
func (e *storeDeploymentEnv) wholeRows(t *testing.T, of rowsOf) []any {
	t.Helper()
	skip := append([]string{"id", "created_at", "updated_at", of.owner}, of.ignored...)
	rows, err := e.Pool.Query(t.Context(), `SELECT to_jsonb(r) - $2::text[] FROM `+of.table+` r WHERE `+of.owner+` = $1`, of.id, skip)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		t.Fatal(err)
	}
	items := make([]any, len(out))
	for i, raw := range out {
		if err := json.Unmarshal(raw, &items[i]); err != nil {
			t.Fatal(err)
		}
	}
	return items
}

// comparable drops what is empty, so that a null column and a field left out are the same, reads
// a number written as text and orders each list.
func comparable(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, item := range x {
			if c := comparable(item); c != nil {
				out[k] = c
			}
		}
		if len(out) > 0 {
			return out
		}
	case []any:
		var out []any
		for _, item := range x {
			out = append(out, comparable(item))
		}
		slices.SortFunc(out, func(a, b any) int {
			x, _ := json.Marshal(a)
			y, _ := json.Marshal(b)
			return bytes.Compare(x, y)
		})
		if len(out) > 0 {
			return out
		}
	case string:
		if n, err := strconv.ParseFloat(x, 64); err == nil {
			return n
		}
		return x
	default:
		return x
	}
	return nil
}

// same compares what the spec says the rows hold with the rows.
func same(t *testing.T, what string, spec, rows any) {
	t.Helper()
	normal := func(v any) (any, []byte) {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var out any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return comparable(out), raw
	}
	a, specJSON := normal(spec)
	b, rowJSON := normal(rows)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("%s: spec = %s\nrows = %s", what, specJSON, rowJSON)
	}
}

// groupWorker is the worker of the deployment groups of an env.
type groupWorker struct {
	e       *storeDeploymentEnv
	ctx     context.Context
	store   *workerdeploymentgroup.Store
	machine *deploymentgroupmachine.Machine
	secrets *secret.Pool
	wake    *wakeup.Notifier
}

func (e *storeDeploymentEnv) worker(t *testing.T) *groupWorker {
	t.Helper()
	wake, err := wakeup.New(e.Pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize))
	secrets, err := secretcol.Config{
		WriteProviderType: secret.ProviderConfig,
		ConfigProvider:    &secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": key}},
	}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	deployments, err := workerdeployment.NewComponentDeployments()
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerdeploymentgroup.New(workerdeploymentgroup.Deps{Pool: e.Pool, Wake: wake, Secrets: secrets, Deployments: deployments})
	if err != nil {
		t.Fatal(err)
	}
	machine, err := deploymentgroupmachine.New(store)
	if err != nil {
		t.Fatal(err)
	}
	return &groupWorker{e: e, ctx: requestctx.WithActor(t.Context(), requestctx.WorkerActor()), store: store, machine: machine, secrets: secrets, wake: wake}
}

// pass runs every Step, then every Action, of the Machine once on its candidates.
func (w *groupWorker) pass(t *testing.T) {
	t.Helper()
	b := reconcile.Backoff{Base: time.Second, Max: time.Minute}
	run := func(ids []entity.RuntimeID, match func(worker.Row[deployment.DeploymentGroupState, deployment.DesiredState]) bool,
		apply func(context.Context, []worker.Row[deployment.DeploymentGroupState, deployment.DesiredState]) ([]reconcile.Result, error),
	) {
		rows, err := w.machine.Current(w.ctx, ids)
		if err != nil {
			t.Fatal(err)
		}
		rows = slices.DeleteFunc(rows, func(r worker.Row[deployment.DeploymentGroupState, deployment.DesiredState]) bool { return !match(r) })
		if len(rows) == 0 {
			return
		}
		if _, err := apply(w.ctx, rows); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range w.machine.Steps() {
		ids, err := s.Candidates(w.ctx, b, 100)
		if err != nil {
			t.Fatal(err)
		}
		tr := s.Transition()
		run(ids, func(r worker.Row[deployment.DeploymentGroupState, deployment.DesiredState]) bool {
			return r.State == tr.From && r.Desired == tr.Desired
		}, s.Apply)
	}
	for _, a := range w.machine.Actions() {
		ids, err := a.Candidates(w.ctx, b, nil, 100)
		if err != nil {
			t.Fatal(err)
		}
		run(ids, func(r worker.Row[deployment.DeploymentGroupState, deployment.DesiredState]) bool {
			return r.State == a.State()
		}, a.Apply)
	}
}

// componentText reads the column of expr of a component joined to its deployment.
func (w *groupWorker) componentText(t *testing.T, id deploymentgroup.DeploymentGroupID, name, expr string) string {
	t.Helper()
	var out string
	err := w.e.Pool.QueryRow(t.Context(), `SELECT COALESCE((`+expr+`)::text, '') FROM deployment_group_components c
		LEFT JOIN deployments d ON d.id = c.deployment_id WHERE c.deployment_group_id = $1 AND c.name = $2`, id.UUID(), name).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// components are the states of the components and whether each has a deployment, as
// "name:state[+]".
func (w *groupWorker) components(t *testing.T, id deploymentgroup.DeploymentGroupID) string {
	t.Helper()
	var out string
	err := w.e.Pool.QueryRow(t.Context(), `SELECT COALESCE(string_agg(c.name || ':' || c.state || CASE WHEN d.id IS NULL THEN '' ELSE '+' END, ' ' ORDER BY c.name), '')
		FROM deployment_group_components c LEFT JOIN deployments d ON d.id = c.deployment_id WHERE c.deployment_group_id = $1`, id.UUID()).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (w *groupWorker) groupState(t *testing.T, id deploymentgroup.DeploymentGroupID) string {
	t.Helper()
	var out string
	if err := w.e.Pool.QueryRow(t.Context(), `SELECT state FROM deployment_groups WHERE id = $1`, id.UUID()).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// serve makes the deployment of the component ready with a running replica of its revision
// that passes the health check, and the URL of its ingress frontend when url is set. The group
// Machine writes neither.
func (w *groupWorker) serve(t *testing.T, id deploymentgroup.DeploymentGroupID, name, url string) {
	t.Helper()
	dep := w.componentText(t, id, name, "d.id")
	w.e.exec(t, `UPDATE deployments SET state = 'ready' WHERE id = $1`, dep)
	if url != "" {
		w.e.address(t, dep, url)
	}
	w.e.exec(t, `UPDATE replica_groups g SET current_revision_id = d.target_revision_id FROM deployments d WHERE d.id = $1 AND g.id = d.primary_replica_group_id`, dep)
	replica := w.e.scan(t, `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
		SELECT id, primary_replica_group_id, target_revision_id, 'running', now(), 'active' FROM deployments WHERE id = $1 RETURNING id`, dep)
	w.e.exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at)
		VALUES ('health_check', $1, 'replica', $2, 'healthy', now())`, replica.String(), replica)
}

// address writes the URL of the ingress frontend of the deployment, as the deployment Machine
// does.
func (e *storeDeploymentEnv) address(t *testing.T, dep, url string) {
	t.Helper()
	e.exec(t, `UPDATE ingress_frontends f SET url = $2, state = 'applied' FROM ingress_backends b
		WHERE b.ingress_id = f.ingress_id AND b.entity_id = $1`, dep, url)
}

// end stands for the deployment Machine: the deployment whose termination is requested ends.
func (w *groupWorker) end(t *testing.T, id deploymentgroup.DeploymentGroupID, name string) {
	t.Helper()
	w.e.exec(t, `UPDATE deployments SET state = 'terminated', terminated_at = now() WHERE id = $1`, w.componentText(t, id, name, "d.id"))
}

// ending are the components whose deployment is asked to terminate and lives.
func (w *groupWorker) ending(t *testing.T, id deploymentgroup.DeploymentGroupID) string {
	t.Helper()
	var out string
	err := w.e.Pool.QueryRow(t.Context(), `SELECT COALESCE(string_agg(c.name, ' ' ORDER BY c.name), '') FROM deployment_group_components c
		JOIN deployments d ON d.id = c.deployment_id WHERE c.deployment_group_id = $1 AND d.desired_state = 'terminated' AND d.state <> 'terminated'`, id.UUID()).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (w *groupWorker) check(t *testing.T, got, want, what string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %q, want %q", what, got, want)
	}
}

// chain creates the group db <- model <- web, web also on db.
func (e *storeDeploymentEnv) chain(t *testing.T) deploymentgroup.DeploymentGroupID {
	t.Helper()
	in := e.GroupOf(t, "svc", e.PlainComponent(t, "db", []int32{5432}), e.ModelComponent(t, "model", "db"), e.PlainComponent(t, "web", nil, "model", "db"))
	return e.createGroup(t, in, map[string]deployment.ModelFile{"model": {Asked: true}}).ID
}

func TestDeploymentGroupIsCreatedInTheOrderOfItsDependenciesAndEndsInReverse(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	// The tokens of a group have no expiry under the shortest maximum of access tokens too.
	e.exec(t, `UPDATE global_settings SET max_access_token_lifetime_days = 1`)
	id := e.chain(t)

	w.pass(t)
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ model:waiting web:waiting", "components")
	// A dependency with no URL is not ready.
	w.serve(t, id, "db", "")
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ model:waiting web:waiting", "components")
	db := w.componentText(t, id, "db", "d.id")
	// The URL of a releasing frontend is not the address.
	e.address(t, db, "http://old.example.com")
	e.exec(t, `UPDATE ingress_frontends f SET state = 'releasing' FROM ingress_backends b
		WHERE b.ingress_id = f.ingress_id AND b.entity_id = $1`, db)
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ model:waiting web:waiting", "components")
	e.address(t, db, "http://db.example.com")
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ model:created+ web:waiting", "components")
	w.serve(t, id, "model", "http://model.example.com")
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ model:created+ web:created+", "components")
	w.check(t, w.groupState(t, id), "creating", "group")
	// Nothing depends on web, so it is ready with no URL.
	w.serve(t, id, "web", "")
	w.pass(t)
	w.check(t, w.groupState(t, id), "ready", "group")
	w.checkTokens(t, id, 3)

	if _, err := e.store.TerminateDeploymentGroup(e.admin, id); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	w.check(t, w.groupState(t, id), "terminating", "group")
	w.pass(t)
	w.check(t, w.ending(t, id), "web", "ending")
	w.end(t, id, "web")
	w.pass(t)
	w.check(t, w.ending(t, id), "model", "ending")
	w.end(t, id, "model")
	w.pass(t)
	w.check(t, w.ending(t, id), "db", "ending")
	w.check(t, w.groupState(t, id), "terminating", "group")
	w.end(t, id, "db")
	w.pass(t)
	w.check(t, w.groupState(t, id), "terminated", "group")
	w.check(t, w.components(t, id), "db:terminated+ model:terminated+ web:terminated+", "components")
}

// checkTokens checks the token of each dependency: encrypted in the dependency with its row id,
// only the hash of its secret with a token row of the ingress of the deployment depended on, and
// a request with it accepted on that ingress and on no other.
func (w *groupWorker) checkTokens(t *testing.T, id deploymentgroup.DeploymentGroupID, want int) {
	t.Helper()
	col, err := secretcol.NewRowBound(w.secrets, schema.DeploymentGroupDependenciesToken)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := w.e.Pool.Query(t.Context(), `SELECT e.id, e.token, k.id, k.ingress_id, k.token_hash,
			k.expires_at IS NULL AND k.user_id IS NULL AND i.entity_type = 'deployment' AND i.entity_id = t.deployment_id
		FROM deployment_group_dependencies e
		JOIN deployment_group_components c ON c.id = e.component_id
		JOIN deployment_group_components t ON t.id = e.depends_on_component_id
		JOIN ingress_access_tokens k ON k.id = e.access_token_id
		JOIN ingresses i ON i.id = k.ingress_id
		WHERE c.deployment_group_id = $1`, id.UUID())
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		id, token uuid.UUID
		ingress   ingress.IngressID
		stored    string
		hash      []byte
		ok        bool
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.stored, &r.token, &r.ingress, &r.hash, &r.ok); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != want {
		t.Fatalf("tokens = %d, want %d", len(got), want)
	}
	for _, r := range got {
		plain, err := col.DecryptFor(t.Context(), r.id, r.stored)
		if err != nil {
			t.Fatal(err)
		}
		prefix, text, _ := strings.Cut(plain, ".")
		hash := sha256.Sum256([]byte(text))
		if !r.ok || prefix != r.token.String() || string(hash[:]) != string(r.hash) || strings.Contains(r.stored, text) {
			t.Fatalf("token row %s does not match its dependency", r.token)
		}
		w.checkAllowed(t, r.ingress, plain)
	}
}

// checkAllowed checks a request with the token as ext_authz judges it.
func (w *groupWorker) checkAllowed(t *testing.T, of ingress.IngressID, token string) {
	t.Helper()
	presented, ok := ingressfrontend.ParseAuthorization([]string{"Bearer " + token})
	if !ok {
		t.Fatal("the token is not read")
	}
	credential, found, err := w.tokens(t).LookupAppCredential(t.Context(), of, presented)
	if err != nil || !found {
		t.Fatalf("credential of the ingress %s: %v, %v", of, found, err)
	}
	if !credential.Allows(of, presented, time.Now()) {
		t.Fatalf("a request on the ingress %s is refused", of)
	}
	if credential.Allows(entity.NewID[ingress.Kind](uuid.Must(uuid.NewV7())), presented, time.Now()) {
		t.Fatal("a request on another ingress is allowed")
	}
}

// tokens is the store ext_authz reads the access tokens with.
func (w *groupWorker) tokens(t *testing.T) *ingressaccesstokenstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), w.e.Pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := ingressaccesstokenstore.New(ingressaccesstokenstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(w.e.Pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: noTokenAudit{}, Positions: writepos.New()},
	}, ingressaccesstokenstore.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// noTokenAudit records nothing: the reads of ext_authz write no audit entry.
type noTokenAudit struct{}

func (noTokenAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// tokenCount is the tokens without an expiry on the ingresses of the deployments of the
// components of the group.
func (e *storeDeploymentEnv) tokenCount(t *testing.T, id deploymentgroup.DeploymentGroupID) int {
	t.Helper()
	return e.count(t, `SELECT count(*) FROM ingress_access_tokens k
		JOIN ingresses i ON i.id = k.ingress_id
		JOIN deployment_group_components c ON c.deployment_id = i.entity_id
		WHERE c.deployment_group_id = $1 AND k.expires_at IS NULL`, id.UUID())
}

// backdate puts the creation and the state changes of the components of the group past the
// dependency timeout.
func (w *groupWorker) backdate(t *testing.T, id deploymentgroup.DeploymentGroupID) {
	t.Helper()
	w.e.exec(t, `UPDATE deployment_group_components SET created_at = now() - interval '1 day', state_changed_at = now() - interval '1 day'
		WHERE deployment_group_id = $1`, id.UUID())
}

func TestDeploymentGroupFailsWhenAComponentIsLate(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	id := e.chain(t)
	w.pass(t)
	w.backdate(t, id)
	w.pass(t)
	w.check(t, w.groupState(t, id), "failed", "group")
	n := e.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure' AND phase = $2 AND error_code = 'dependency_timeout'`,
		id.UUID(), deployment.PhaseFailGroupCreating)
	if n != 1 {
		t.Fatalf("failure rows of the timeout = %d, want 1", n)
	}
	// The deployment made stays; model and web wait for db, which did not finish in time.
	w.check(t, w.componentText(t, id, "db", "c.state || d.desired_state"), "failedready", "db")

	if _, err := e.store.TerminateDeploymentGroup(e.admin, id); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	w.pass(t)
	w.check(t, w.ending(t, id), "db", "ending")
	w.end(t, id, "db")
	w.pass(t)
	w.check(t, w.groupState(t, id), "terminated", "group")
}

// ready creates the group db <- api and runs it until it is ready.
func (e *storeDeploymentEnv) ready(t *testing.T, w *groupWorker) deploymentgroup.DeploymentGroupID {
	t.Helper()
	in := e.GroupOf(t, "svc", e.PlainComponent(t, "db", []int32{5432}), e.PlainComponent(t, "api", nil, "db"))
	id := e.createGroup(t, in, nil).ID
	w.pass(t)
	w.serve(t, id, "db", "http://db.example.com")
	w.pass(t)
	w.serve(t, id, "api", "")
	w.pass(t)
	w.check(t, w.groupState(t, id), "ready", "group")
	return id
}

func TestDeploymentGroupReadyKeepsItsStateWhenAnAddedComponentIsLate(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	id := e.ready(t, w)
	_, err := e.store.AddDeploymentGroupComponent(e.admin, deployment.AddDeploymentGroupComponentInput{
		GroupID: id, Component: e.PlainComponent(t, "extra", nil, "db")}, deployment.ModelFile{})
	if err != nil {
		t.Fatal(err)
	}
	// A component that was ready stays so however long ago it was added.
	w.backdate(t, id)
	e.exec(t, `UPDATE deployments SET state = 'deploying' WHERE id = $1`, w.componentText(t, id, "api", "d.id"))
	w.pass(t)
	w.pass(t)
	w.check(t, w.components(t, id), "api:created+ db:created+ extra:failed+", "components")
	w.check(t, w.groupState(t, id), "ready", "group")
}

func TestDeploymentGroupRemovesAComponentAfterItsDeploymentEnded(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	id := e.ready(t, w)
	dep := w.componentText(t, id, "api", "d.id")
	if _, err := e.store.RemoveDeploymentGroupComponent(e.admin, deployment.RemoveDeploymentGroupComponentInput{GroupID: id, Name: "api"}); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	w.check(t, w.ending(t, id), "api", "ending")
	// The token the component received stays until its deployment ended.
	w.checkTokens(t, id, 1)
	w.end(t, id, "api")
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+", "components")
	if n := e.tokenCount(t, id); n != 0 {
		t.Fatalf("%d tokens are left", n)
	}
	if n := e.count(t, `SELECT count(*) FROM deployments WHERE id = $1`, dep); n != 1 {
		t.Fatalf("the deployment of the removed component: %d rows", n)
	}
}

// The token of a dependency goes with the ingress of the deployment depended on, once the
// addresses of that deployment are closed after the group ended it.
func TestDeploymentGroupTokenGoesWithTheTargetIngress(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	id := e.ready(t, w)
	db := w.componentText(t, id, "db", "d.id")
	if _, err := e.store.TerminateDeploymentGroup(e.admin, id); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	w.pass(t)
	w.end(t, id, "api")
	w.pass(t)
	w.end(t, id, "db")
	w.pass(t)
	w.check(t, w.groupState(t, id), "terminated", "group")
	// The address is releasing and the token stays until the worker closes it.
	w.checkTokens(t, id, 1)

	released, err := workerreleasedfrontend.New(e.Pool, releasedWaker{})
	if err != nil {
		t.Fatal(err)
	}
	frontend := e.scan(t, `SELECT f.id FROM ingress_frontends f JOIN ingress_backends b ON b.ingress_id = f.ingress_id WHERE b.entity_id = $1`, db)
	if err := released.Remove(w.ctx, entity.NewFieldID[ingressentity.Kind](frontend)); err != nil {
		t.Fatal(err)
	}
	if n := e.tokenCount(t, id); n != 0 {
		t.Fatalf("%d tokens are left", n)
	}
	if n := e.count(t, `SELECT count(*) FROM deployment_group_dependencies WHERE access_token_id IS NULL AND token IS NOT NULL`); n != 1 {
		t.Fatalf("dependencies with no token row = %d, want 1", n)
	}
}

// A group that ended is purged with the tokens of its dependencies.
func TestDeploymentGroupPurgeRemovesItsTokens(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	id := e.ready(t, w)
	if _, err := e.store.TerminateDeploymentGroup(e.admin, id); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	w.pass(t)
	w.end(t, id, "api")
	w.pass(t)
	w.end(t, id, "db")
	w.pass(t)
	w.check(t, w.groupState(t, id), "terminated", "group")
	w.checkTokens(t, id, 1)

	if _, err := e.store.PurgeDeploymentGroup(e.admin, id); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM ingress_access_tokens`); n != 0 {
		t.Fatalf("%d tokens are left", n)
	}
}

// releasingTargets releases the addresses of the other deployments after it creates one, as a
// release that commits between the read of the readiness and the issue of the tokens does.
type releasingTargets struct {
	*workerdeployment.ComponentDeployments
}

func (r releasingTargets) Create(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, spec deployment.DeploymentGroupSpec) (string, error) {
	reason, err := r.ComponentDeployments.Create(ctx, tx, id, spec)
	if err != nil || reason != "" {
		return reason, err
	}
	_, err = tx.Exec(ctx, `UPDATE ingress_frontends f SET state = 'releasing' FROM ingress_backends b
		WHERE b.ingress_id = f.ingress_id AND b.entity_id <> $1`, id.UUID())
	return "", err
}

// A component whose dependency has no address when its token is issued is not made and records
// no failure; it is made once the address is there.
func TestDeploymentGroupWaitsForATargetAddress(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	in := e.GroupOf(t, "svc", e.PlainComponent(t, "db", []int32{5432}), e.PlainComponent(t, "api", nil, "db"))
	id := e.createGroup(t, in, nil).ID
	w.pass(t)
	w.serve(t, id, "db", "http://db.example.com")
	deployments, err := workerdeployment.NewComponentDeployments()
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerdeploymentgroup.New(workerdeploymentgroup.Deps{Pool: e.Pool, Wake: w.wake, Secrets: w.secrets,
		Deployments: releasingTargets{ComponentDeployments: deployments}})
	if err != nil {
		t.Fatal(err)
	}

	created, err := store.CreateComponents(w.ctx, deployment.DeploymentGroupCreating, []deploymentgroup.DeploymentGroupID{id})
	if err != nil || len(created.Done) != 0 || len(created.Failed) != 0 {
		t.Fatalf("created = %+v, %v", created, err)
	}
	w.check(t, w.components(t, id), "api:waiting db:created+", "components")
	if n := e.count(t, `SELECT count(*) FROM ingress_access_tokens`); n != 0 {
		t.Fatalf("%d tokens were made", n)
	}
	w.pass(t)
	w.check(t, w.components(t, id), "api:created+ db:created+", "components")
	w.checkTokens(t, id, 1)
}

// createRoutine runs run as a routine.
type createRoutine struct {
	name string
	run  func(context.Context) error
}

func (r createRoutine) Name() string { return r.name }

func (r createRoutine) Run(ctx context.Context) error { return r.run(ctx) }

func TestDeploymentGroupConcurrentCreationMakesEachComponentOnce(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	in := e.GroupOf(t, "svc", e.PlainComponent(t, "a", nil), e.PlainComponent(t, "b", nil), e.PlainComponent(t, "c", nil))
	id := e.createGroup(t, in, nil).ID
	g, _ := routine.NewGroup(w.ctx)
	for i := range 4 {
		g.Go(createRoutine{name: fmt.Sprint("create-", i), run: func(ctx context.Context) error {
			_, err := w.store.CreateComponents(ctx, deployment.DeploymentGroupCreating, []deploymentgroup.DeploymentGroupID{id})
			return err
		}})
	}
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	w.check(t, w.components(t, id), "a:created+ b:created+ c:created+", "components")
	if n := e.count(t, `SELECT count(*) FROM deployments WHERE project_id = $1`, e.project); n != 3 {
		t.Fatalf("deployments = %d, want 3", n)
	}
	if n := e.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure'`, id.UUID()); n != 0 {
		t.Fatalf("failures = %d", n)
	}
}

func TestDeploymentGroupMakesNothingAfterItsTerminationIsRequested(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	id := e.chain(t)
	if _, err := e.store.TerminateDeploymentGroup(e.admin, id); err != nil {
		t.Fatal(err)
	}
	created, err := w.store.CreateComponents(w.ctx, deployment.DeploymentGroupCreating, []deploymentgroup.DeploymentGroupID{id})
	if err != nil || len(created.Done) != 0 || len(created.Failed) != 0 {
		t.Fatalf("created = %+v, %v", created, err)
	}
	w.pass(t)
	w.pass(t)
	w.check(t, w.components(t, id), "db:terminated model:terminated web:terminated", "components")
	w.check(t, w.groupState(t, id), "terminated", "group")
}

// graphRows are the nodes of the id, the scopes each is in and the scopes that govern it,
// without the ids of the nodes.
func (e *storeDeploymentEnv) graphRows(t *testing.T, id uuid.UUID) []any {
	t.Helper()
	var raw []byte
	err := e.Pool.QueryRow(t.Context(), `SELECT COALESCE(jsonb_agg(r), '[]') FROM (
		SELECT 'member' AS edge, v.entity_type, s.entity_type AS scope_type, s.entity_id AS scope_id, m.capped::text AS value
		FROM virtual_entities v
		JOIN entity_memberships m ON m.member_entity_id = v.id
		JOIN virtual_entities s ON s.id = m.virtual_entity_id
		WHERE v.entity_id = $1
		UNION ALL
		SELECT 'binding', v.entity_type, s.entity_type, s.entity_id, b.permission_cap::text
		FROM virtual_entities v
		JOIN scope_bindings b ON b.virtual_entity_id = v.id
		JOIN virtual_entities s ON s.id = b.scope_entity_id
		WHERE v.entity_id = $1) r`, id).Scan(&raw)
	if err != nil {
		t.Fatal(err)
	}
	var out []any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// sameDeployment compares every row of the deployment a component made with those of the
// standalone creation of the same input.
func (e *storeDeploymentEnv) sameDeployment(t *testing.T, made, alone uuid.UUID) {
	t.Helper()
	// compare writes the id of made in its rows as the other one.
	compare := func(what string, a, b []any) {
		t.Helper()
		raw, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		var renamed []any
		if err := json.Unmarshal([]byte(strings.ReplaceAll(string(raw), made.String(), alone.String())), &renamed); err != nil {
			t.Fatal(err)
		}
		same(t, what, renamed, b)
	}
	table := func(name, owner string, a, b uuid.UUID, ignored ...string) {
		t.Helper()
		compare(name, e.wholeRows(t, rowsOf{table: name, owner: owner, id: a, ignored: ignored}),
			e.wholeRows(t, rowsOf{table: name, owner: owner, id: b, ignored: ignored}))
	}
	// The one the test creates alone is renamed, so that both may be in the project.
	table("deployments", "id", made, alone, "name", "state_changed_at", "primary_replica_group_id", "target_revision_id")
	table("replica_groups", "deployment_id", made, alone, "session_group_id", "state_changed_at")
	session := `SELECT session_group_id FROM replica_groups WHERE deployment_id = $1`
	table("session_groups", "id", e.scan(t, session, made), e.scan(t, session, alone))
	table("agent_deployment_relations", "deployment_id", made, alone)
	table("deployment_revisions", "deployment_id", made, alone)
	revision := `SELECT id FROM deployment_revisions WHERE deployment_id = $1`
	a, b := e.scan(t, revision, made), e.scan(t, revision, alone)
	for _, name := range []string{"deployment_revision_resource_slots", "deployment_revision_mounts",
		"deployment_revision_ports"} {
		table(name, "deployment_revision_id", a, b)
	}
	table("model_deployments", "id", made, alone)
	table("model_revisions", "model_deployment_id", made, alone, "deployment_revision_id")
	model := `SELECT COALESCE((SELECT id FROM model_revisions WHERE model_deployment_id = $1), $1)`
	a, b = e.scan(t, model, made), e.scan(t, model, alone)
	for _, name := range []string{"model_revision_resource_slots", "model_revision_mounts", "model_revision_preset_values"} {
		table(name, "model_revision_id", a, b)
	}
	compare("graph", e.graphRows(t, made), e.graphRows(t, alone))
	history := func(id uuid.UUID) []any {
		var raw []byte
		err := e.Pool.QueryRow(t.Context(), `SELECT jsonb_agg(jsonb_build_object('type', target_type, 'category', category,
			'from', from_state, 'to', to_state, 'result', result)) FROM transition_history WHERE target_id = $1`, id).Scan(&raw)
		if err != nil {
			t.Fatal(err)
		}
		var out []any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	compare("history", history(made), history(alone))
}

func TestDeploymentGroupComponentDeploymentsEqualStandaloneOnes(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	model, plain := e.SpecInputs(t)
	e.ProfileOfEveryContent(t)
	id := e.createGroup(t, e.GroupOf(t, "svc", model, plain), deploymentstoretest.DefinitionFile()).ID

	served, err := e.store.CreateModel(e.admin, model.Create, deploymentstoretest.DefinitionFile()["model"])
	if err != nil {
		t.Fatal(err)
	}
	web, err := e.store.Create(e.admin, plain.Create)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE deployments SET name = 'alone-' || name WHERE id = ANY($1)`, []uuid.UUID{served.ID.UUID(), web.ID.UUID()})
	w.pass(t)
	w.check(t, w.components(t, id), "model:created+ web:created+", "components")

	for name, alone := range map[string]uuid.UUID{"model": served.ID.UUID(), "web": web.ID.UUID()} {
		made := uuid.MustParse(w.componentText(t, id, name, "d.id"))
		w.check(t, w.componentText(t, id, name, "d.name"), name, "name")
		w.check(t, w.componentText(t, id, name, "(SELECT v.cuda_devices FROM deployment_revisions v WHERE v.deployment_id = d.id)"), "1", "devices")
		e.sameDeployment(t, made, alone)
		// The content the worker copied, which the comparison above has as that of the other.
		w.check(t, w.componentText(t, id, name, `(SELECT concat_ws(' ', v.content_complete, v.container_uid, v.container_main_gid, v.supplementary_gids,
			v.use_sudo, v.interpolation_delimiters -> 0 ->> 'start', v.image_command, v.image_service_ports)
			FROM deployment_revisions v WHERE v.deployment_id = d.id)`), "t 2000 3000 {4000} t [[ {/run,serve} web:http:8000", "content")
	}
	made := w.componentText(t, id, "model", "d.id")
	if n := e.count(t, `SELECT cuda_devices FROM model_revisions WHERE model_deployment_id = $1`, made); n != 1 {
		t.Fatalf("devices of the model revision = %d, want 1", n)
	}
}

// A component stored with no mark of a complete content is made with an incomplete revision.
func TestDeploymentGroupComponentStoredWithNoContentIsIncomplete(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	_, plain := e.SpecInputs(t)
	id := e.createGroup(t, e.GroupOf(t, "svc", plain), nil).ID
	e.exec(t, `UPDATE deployment_group_components SET spec = spec #- '{Revision,content}' WHERE deployment_group_id = $1`, id.UUID())
	w.pass(t)
	w.check(t, w.components(t, id), "web:created+", "components")
	w.check(t, w.componentText(t, id, "web", "(SELECT v.content_complete FROM deployment_revisions v WHERE v.deployment_id = d.id)"), "false", "complete")
}

// A component that was ready neither fails its creating group nor holds it back when it stops
// being ready.
func TestDeploymentGroupKeepsAComponentThatWasReady(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	// half creates two components, of which the first becomes ready, then stops being so
	// past the dependency timeout.
	half := func(name, lost, other string) deploymentgroup.DeploymentGroupID {
		id := e.createGroup(t, e.GroupOf(t, name, e.PlainComponent(t, lost, nil), e.PlainComponent(t, other, nil)), nil).ID
		w.pass(t)
		w.serve(t, id, lost, "")
		w.pass(t)
		w.check(t, w.componentText(t, id, lost, "c.ready_at IS NOT NULL"), "true", "was ready")
		e.exec(t, `UPDATE deployments SET state = 'deploying' WHERE id = $1`, w.componentText(t, id, lost, "d.id"))
		e.exec(t, `UPDATE deployment_group_components SET created_at = now() - interval '1 day' WHERE deployment_group_id = $1 AND name = $2`, id.UUID(), lost)
		w.pass(t)
		w.check(t, w.groupState(t, id), "creating", "group")
		return id
	}
	id := half("svc", "db", "web")
	w.serve(t, id, "web", "")
	w.pass(t)
	w.check(t, w.groupState(t, id), "ready", "group")

	// One never ready still fails its group.
	id = half("late", "x", "y")
	e.exec(t, `UPDATE deployment_group_components SET created_at = now() - interval '1 day' WHERE deployment_group_id = $1 AND name = 'y'`, id.UUID())
	w.pass(t)
	w.check(t, w.groupState(t, id), "failed", "group")
}

// latestFailure is the attempts of the last row of create_components of the group, and 0 when
// that row is a success.
func (w *groupWorker) latestFailure(t *testing.T, id deploymentgroup.DeploymentGroupID) int {
	t.Helper()
	return w.e.count(t, `SELECT CASE WHEN result = 'failure' THEN attempts ELSE 0 END FROM transition_history
		WHERE target_id = $1 AND phase = 'create_components' ORDER BY created_at DESC, id DESC LIMIT 1`, id.UUID())
}

// hold keeps the failures of the group within their backoff until expire.
func (w *groupWorker) hold(t *testing.T, id deploymentgroup.DeploymentGroupID) {
	t.Helper()
	w.e.exec(t, `UPDATE transition_history SET updated_at = now() + interval '1 hour' WHERE target_id = $1`, id.UUID())
}

// expire ends the backoff of the failures of the group.
func (w *groupWorker) expire(t *testing.T, id deploymentgroup.DeploymentGroupID) {
	t.Helper()
	w.e.exec(t, `UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1`, id.UUID())
}

// The marks sentWakeUps makes of its own.
const firstTickMark, laterTickMark = "test-first-tick", "test-later-tick"

// sentWakeUps runs wake and returns the payloads conn receives for the marks made so far. It
// reads up to a second mark of its own, made once the first one arrived: that one is sent by a
// later tick, so every earlier payload has arrived, however slow the machine is.
func sentWakeUps(t *testing.T, conn *pgxpool.Conn, wake *wakeup.Notifier) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), waitFor)
	defer cancel()
	wake.NotifyPayload(firstTickMark)
	g, _ := routine.NewGroup(ctx)
	g.Go(createRoutine{name: "wake", run: wake.Run})
	payloads, err := readWakeUps(wakeReader{ctx: ctx, stop: cancel, conn: conn, wake: wake})
	_ = g.Wait()
	if err != nil {
		t.Fatalf("read the wake-ups: %v", err)
	}
	return payloads
}

// wakeReader is what readWakeUps reads with.
type wakeReader struct {
	ctx  context.Context
	stop context.CancelFunc
	conn *pgxpool.Conn
	wake *wakeup.Notifier
}

// readWakeUps reads the payloads up to laterTickMark and then ends the notifier.
func readWakeUps(r wakeReader) ([]string, error) {
	defer r.stop()
	var payloads []string
	for {
		note, err := r.conn.Conn().WaitForNotification(r.ctx)
		switch {
		case err != nil:
			return nil, err
		case note.Payload == laterTickMark:
			return payloads, nil
		case note.Payload == firstTickMark:
			r.wake.NotifyPayload(laterTickMark)
		default:
			payloads = append(payloads, note.Payload)
		}
	}
}

// wakeUps runs the notifier of the worker and returns the next payload it sends, "" for none.
func (w *groupWorker) wakeUps(t *testing.T, fn func()) string {
	t.Helper()
	conn, err := w.e.Pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(t.Context(), "LISTEN "+wakeup.Channel); err != nil {
		t.Fatal(err)
	}
	fn()
	if payloads := sentWakeUps(t, conn, w.wake); len(payloads) > 0 {
		return payloads[0]
	}
	return ""
}

// A refused component is recorded and tried again after the backoff; it does not stop the
// others, whose deployments are woken.
func TestDeploymentGroupRefusedComponentIsTriedAgain(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	broken := e.PlainComponent(t, "a", nil)
	in := e.GroupOf(t, "svc", broken, e.PlainComponent(t, "b", nil))
	id := e.createGroup(t, in, nil).ID
	image := broken.Create.Revision.ImageID.UUID()
	e.exec(t, `UPDATE images SET state = 'deleted', deleted_at = now() WHERE id = $1`, image)

	note := w.wakeUps(t, func() {
		created, err := w.store.CreateComponents(w.ctx, deployment.DeploymentGroupCreating, []deploymentgroup.DeploymentGroupID{id})
		if err != nil || len(created.Failed) != 1 || len(created.Done) != 0 {
			t.Fatalf("created = %+v, %v", created, err)
		}
	})
	w.check(t, note, string(deployment.Type()), "wake-up")
	w.check(t, w.components(t, id), "a:waiting b:created+", "components")
	if n := w.latestFailure(t, id); n != 1 {
		t.Fatalf("attempts = %d, want 1", n)
	}
	w.hold(t, id)
	w.pass(t)
	if n := w.latestFailure(t, id); n != 1 {
		t.Fatalf("attempts within the backoff = %d, want 1", n)
	}
	w.expire(t, id)
	w.pass(t)
	if n := w.latestFailure(t, id); n != 2 {
		t.Fatalf("attempts = %d, want 2", n)
	}

	e.exec(t, `UPDATE images SET state = 'ready', deleted_at = NULL WHERE id = $1`, image)
	w.expire(t, id)
	w.pass(t)
	w.check(t, w.components(t, id), "a:created+ b:created+", "components")
	if n := w.latestFailure(t, id); n != 0 {
		t.Fatalf("the success left a failure of %d attempts", n)
	}

	// After a success the next refusal counts from 1. A component is added to a ready group
	// only.
	w.serve(t, id, "a", "")
	w.serve(t, id, "b", "")
	w.pass(t)
	w.check(t, w.groupState(t, id), "ready", "group")
	add := func(name string) uuid.UUID {
		in := e.PlainComponent(t, name, nil)
		if _, err := e.store.AddDeploymentGroupComponent(e.admin, deployment.AddDeploymentGroupComponentInput{GroupID: id, Component: in}, deployment.ModelFile{}); err != nil {
			t.Fatal(err)
		}
		image := in.Create.Revision.ImageID.UUID()
		e.exec(t, `UPDATE images SET state = 'deleted', deleted_at = now() WHERE id = $1`, image)
		return image
	}
	refused := func(want int) {
		t.Helper()
		w.pass(t)
		if n := w.latestFailure(t, id); n != want {
			t.Fatalf("attempts = %d, want %d", n, want)
		}
	}
	image = add("c")
	refused(1)
	w.expire(t, id)
	refused(2)
	e.exec(t, `UPDATE images SET state = 'ready', deleted_at = NULL WHERE id = $1`, image)
	w.expire(t, id)
	refused(0)
	add("d")
	refused(1)
}

// fail records a failure of the phase of the group, as the loop of the worker does.
func (w *groupWorker) fail(t *testing.T, id deploymentgroup.DeploymentGroupID, phase string) {
	t.Helper()
	state := lifecycle.State(w.groupState(t, id))
	err := pgx.BeginFunc(w.ctx, w.e.Pool, func(tx pgx.Tx) error {
		return history.New().Record(w.ctx, tx, history.Changes{Failures: []history.Failure{{Target: id.Runtime(), State: state, Phase: phase, Message: "x"}}})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (w *groupWorker) candidates(t *testing.T, id deploymentgroup.DeploymentGroupID, phase string) int {
	t.Helper()
	got, err := w.store.GroupCandidates(w.ctx, deployment.GroupQuery{Phase: phase, From: deployment.DeploymentGroupState(w.groupState(t, id)),
		Scan: deployment.Scan[deploymentgroup.Kind]{Backoff: deployment.Backoff{Base: time.Minute, Max: time.Minute}, Limit: 10}})
	if err != nil {
		t.Fatal(err)
	}
	return len(got)
}

func TestDeploymentGroupPhasesWaitForTheBackoff(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	id := e.chain(t)
	waits := func(phase string) {
		t.Helper()
		if n := w.candidates(t, id, phase); n != 1 {
			t.Fatalf("%s: candidates = %d, want 1", phase, n)
		}
		w.fail(t, id, phase)
		if n := w.candidates(t, id, phase); n != 0 {
			t.Fatalf("%s: candidates within the backoff = %d, want 0", phase, n)
		}
		w.expire(t, id)
		if n := w.candidates(t, id, phase); n != 1 {
			t.Fatalf("%s: candidates after the backoff = %d, want 1", phase, n)
		}
	}
	waits(deployment.PhaseCreateComponents)
	w.pass(t)
	if _, err := e.store.TerminateDeploymentGroup(e.admin, id); err != nil {
		t.Fatal(err)
	}
	waits(deployment.PhaseBeginTerminating)
	q := deployment.GroupQuery{Phase: deployment.PhaseBeginTerminating, From: deployment.DeploymentGroupCreating}
	if _, err := w.store.MoveGroups(w.ctx, q, deployment.DeploymentGroupTerminating, []deploymentgroup.DeploymentGroupID{id}); err != nil {
		t.Fatal(err)
	}
	waits(deployment.PhaseEndComponents)
}

// Groups with nothing to do do not fill the limit of the candidates.
func TestDeploymentGroupCandidatesLeaveOutIdleGroups(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	// Each waits for its component to be ready.
	for i := range 3 {
		e.createGroup(t, e.GroupOf(t, fmt.Sprint("idle-", i), e.PlainComponent(t, fmt.Sprint("idle-", i), nil)), nil)
	}
	w.pass(t)
	busy := e.createGroup(t, e.GroupOf(t, "busy", e.PlainComponent(t, "busy", nil)), nil).ID
	got, err := w.store.GroupCandidates(w.ctx, deployment.GroupQuery{Phase: deployment.PhaseCreateComponents, From: deployment.DeploymentGroupCreating,
		Scan: deployment.Scan[deploymentgroup.Kind]{Limit: 1}})
	if err != nil || !slices.Equal(got, []deploymentgroup.DeploymentGroupID{busy}) {
		t.Fatalf("candidates = %v, %v, want %s", got, err, busy)
	}
	got, err = w.store.GroupCandidates(w.ctx, deployment.GroupQuery{Phase: deployment.PhaseCreateComponents, From: deployment.DeploymentGroupCreating,
		Scan: deployment.Scan[deploymentgroup.Kind]{Skip: []deploymentgroup.DeploymentGroupID{busy}, Limit: 1}})
	if err != nil || len(got) != 0 {
		t.Fatalf("candidates with skip = %v, %v", got, err)
	}
}

// brokenDeployments ends the creation of the deployment named name in an error, as a lost
// connection does.
type brokenDeployments struct {
	*workerdeployment.ComponentDeployments
	name string
}

func (b brokenDeployments) Create(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, spec deployment.DeploymentGroupSpec) (string, error) {
	if spec.Deployment.Name == b.name {
		return "", errors.New("connection reset")
	}
	return b.ComponentDeployments.Create(ctx, tx, id, spec)
}

// An error of a creation is recorded apart from a refusal, and it does not make the loop apply
// the other groups of the batch again.
func TestDeploymentGroupCreationErrorIsNotARefusal(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	deployments, err := workerdeployment.NewComponentDeployments()
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerdeploymentgroup.New(workerdeploymentgroup.Deps{Pool: e.Pool, Wake: w.wake, Secrets: w.secrets,
		Deployments: brokenDeployments{ComponentDeployments: deployments, name: "lost"}})
	if err != nil {
		t.Fatal(err)
	}
	broken := e.PlainComponent(t, "refused", nil)
	refused := e.createGroup(t, e.GroupOf(t, "one", broken), nil).ID
	lost := e.createGroup(t, e.GroupOf(t, "two", e.PlainComponent(t, "lost", nil)), nil).ID
	e.exec(t, `UPDATE images SET state = 'deleted', deleted_at = now() WHERE id = $1`, broken.Create.Revision.ImageID.UUID())

	created, err := store.CreateComponents(w.ctx, deployment.DeploymentGroupCreating, []deploymentgroup.DeploymentGroupID{refused, lost})
	if err != nil || len(created.Failed) != 2 || len(created.Done) != 0 {
		t.Fatalf("created = %+v, %v", created, err)
	}
	for id, code := range map[deploymentgroup.DeploymentGroupID]string{refused: deployment.CodeComponentRejected, lost: deployment.CodeComponentError} {
		n := e.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure' AND attempts = 1 AND error_code = $2`, id.UUID(), code)
		if n != 1 {
			t.Fatalf("failures with %s = %d, want 1", code, n)
		}
	}
	w.check(t, w.components(t, lost), "lost:waiting", "components")
}

// One batch moves, records and deletes what is of its due groups only.
func TestDeploymentGroupBatchChangesTheDueGroupsOnly(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	var ids []deploymentgroup.DeploymentGroupID
	for _, n := range []string{"one", "two", "kept"} {
		in := e.GroupOf(t, n, e.PlainComponent(t, "db-"+n, []int32{5432}), e.PlainComponent(t, "api-"+n, nil, "db-"+n))
		id := e.createGroup(t, in, nil).ID
		w.pass(t)
		w.serve(t, id, "db-"+n, "http://"+n+".example.com")
		w.pass(t)
		w.serve(t, id, "api-"+n, "")
		w.pass(t)
		w.check(t, w.groupState(t, id), "ready", "group")
		ids = append(ids, id)
	}
	tokens := func(id deploymentgroup.DeploymentGroupID) int { return e.tokenCount(t, id) }
	for i, n := range []string{"one", "two"} {
		if _, err := e.store.RemoveDeploymentGroupComponent(e.admin, deployment.RemoveDeploymentGroupComponentInput{GroupID: ids[i], Name: "api-" + n}); err != nil {
			t.Fatal(err)
		}
	}
	end := func(want ...deploymentgroup.DeploymentGroupID) {
		t.Helper()
		got, err := w.store.EndComponents(w.ctx, deployment.DeploymentGroupReady, ids)
		if err != nil || len(got) != len(want) || slices.Contains(got, ids[2]) {
			t.Fatalf("ended = %v, %v, want %v", got, err, want)
		}
	}
	end(ids[:2]...)
	w.end(t, ids[0], "api-one")
	w.end(t, ids[1], "api-two")
	end(ids[:2]...)
	for i, n := range []string{"one", "two"} {
		w.check(t, w.components(t, ids[i]), "db-"+n+":created+", "components")
		if got := tokens(ids[i]); got != 0 {
			t.Fatalf("%s: %d tokens are left", n, got)
		}
	}
	w.check(t, w.components(t, ids[2]), "api-kept:created+ db-kept:created+", "components")
	if got := tokens(ids[2]); got != 1 {
		t.Fatalf("kept: %d tokens, want 1", got)
	}

	for _, id := range ids[:2] {
		if _, err := e.store.TerminateDeploymentGroup(e.admin, id); err != nil {
			t.Fatal(err)
		}
	}
	q := deployment.GroupQuery{Phase: deployment.PhaseBeginTerminating, From: deployment.DeploymentGroupReady}
	moved, err := w.store.MoveGroups(w.ctx, q, deployment.DeploymentGroupTerminating, ids)
	if err != nil || len(moved) != 2 || slices.Contains(moved, ids[2]) {
		t.Fatalf("moved = %v, %v, want %v", moved, err, ids[:2])
	}
	for i, want := range []int{1, 1, 0} {
		got := e.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1 AND category = 'state' AND to_state = 'terminating'`, ids[i].UUID())
		if got != want {
			t.Fatalf("group %d: %d history rows of the move, want %d", i, got, want)
		}
	}
}

// A component waiting for another one is made with the device model its model is merged into,
// and a model only a waiting component names is not purged.
func TestWaitingComponentFollowsTheMergeOfItsDeviceModel(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	agent := e.scan(t, `INSERT INTO agents (name, resource_group_id, version, architecture)
		VALUES ('gpu-agent', $1, '1', 'x86_64') RETURNING id`, e.Group)
	source, target := e.DeviceModel(t, agent), e.DeviceModel(t, agent)
	web := e.PlainComponent(t, "web", nil, "db")
	web.Create.Revision.DeviceModelID = &source
	web.Create.Revision.Slots = []deployment.SlotInput{e.GPUSlot(t)}
	id := e.createGroup(t, e.GroupOf(t, "svc", e.PlainComponent(t, "db", []int32{8000}), web), nil).ID
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ web:waiting", "before the merge")

	models := devicemodelstoretest.New(t, e.Pool)
	wantPurge := func(id devicemodelentity.DeviceModelID) {
		t.Helper()
		// The devices of the model go first, so that only the revisions and the component are left.
		e.exec(t, `DELETE FROM agent_devices WHERE device_model_id = $1`, id.UUID())
		_, err := models.Purge(e.admin, id)
		if kind, _ := errcode.KindOf(err); kind != errcode.Conflict {
			t.Fatalf("err = %v, want kind %s", err, errcode.Conflict)
		}
	}
	if _, err := models.Merge(e.admin, devicemodeldomain.MergeInput{SourceID: source, TargetID: target}); err != nil {
		t.Fatal(err)
	}
	wantPurge(target)
	e.DeviceModelDevice(t, target, agent)

	w.serve(t, id, "db", "http://db")
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ web:created+", "after the merge")
	w.check(t, w.componentText(t, id, "web", "(SELECT v.device_model_id FROM deployment_revisions v WHERE v.deployment_id = d.id)"),
		target.UUID().String(), "device model of the revision")
}

// frontendsOf are the frontends of the deployments of the components of a group, as
// "purpose:port" in the order of the port.
func (e *storeDeploymentEnv) frontendsOf(t *testing.T, group deploymentgroup.DeploymentGroupID) string {
	t.Helper()
	var out string
	err := e.Pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(g.purpose || ':' || coalesce(b.port::text, 'first'), ' ' ORDER BY b.port, g.purpose), '')
		FROM ingress_backends b
		JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
		JOIN ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
		WHERE b.entity_id IN (SELECT deployment_id FROM deployment_group_components WHERE deployment_group_id = $1)`, group.UUID()).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The deployment of a component has the ingress frontends of its list, one in the default
// authenticated group with none specified and none with an empty one, made once by two passes.
// A component whose project may no longer use a group, or whose stored port its revision does
// not have, is refused with nothing written.
func TestDeploymentGroupComponentHasTheIngressFrontends(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	public := e.Frontend(t, "public", 8001)
	of := func(list []deployment.FrontendInput) deployment.DeploymentGroupComponentInput {
		c := e.PlainComponent(t, "web", []int32{8000, 8001})
		c.Create.Frontends = list
		return c
	}
	listed := e.createGroup(t, e.GroupOf(t, "listed", of([]deployment.FrontendInput{public, e.Frontend(t, "authenticated", 8000)})), nil).ID
	unspecified := e.createGroup(t, e.GroupOf(t, "unspecified", of(nil)), nil).ID
	none := e.createGroup(t, e.GroupOf(t, "none", of([]deployment.FrontendInput{})), nil).ID
	w.pass(t)
	w.pass(t)
	w.check(t, e.frontendsOf(t, listed), "authenticated:8000 public:8001", "listed")
	w.check(t, e.frontendsOf(t, unspecified), "authenticated:first", "unspecified")
	w.check(t, e.frontendsOf(t, none), "", "empty list")
	w.check(t, w.components(t, none), "web:created+", "empty list")

	absent := e.createGroup(t, e.GroupOf(t, "absent", of([]deployment.FrontendInput{public})), nil).ID
	e.exec(t, `UPDATE deployment_group_components SET spec = jsonb_set(spec, '{Deployment,Frontends,0,TargetPort}', '9000')
		WHERE deployment_group_id = $1`, absent.UUID())
	later := e.createGroup(t, e.GroupOf(t, "later", of([]deployment.FrontendInput{e.Frontend(t, "authenticated", 8000), public})), nil).ID
	e.exec(t, `DELETE FROM entity_ingress_gateway_group_relations r USING ingress_gateway_groups g
		WHERE g.id = r.ingress_gateway_group_id AND g.purpose = 'public' AND r.entity_type = 'project'`)
	w.pass(t)
	for name, id := range map[string]deploymentgroup.DeploymentGroupID{"absent port": absent, "group not allowed": later} {
		n := e.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure' AND error_code = $2`,
			id.UUID(), deployment.CodeComponentRejected)
		if n != 1 {
			t.Errorf("%s: rejections = %d", name, n)
		}
		w.check(t, w.components(t, id), "web:waiting", name)
		w.check(t, e.frontendsOf(t, id), "", name)
	}
}

// A dependency with a list is addressed as one with a single frontend: by the first port of the
// revision that has a frontend, so the token is of the ingress of that port.
func TestDeploymentGroupAddressesADependencyByItsFirstListedPort(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	db := e.PlainComponent(t, "db", []int32{8000, 8001})
	db.Create.Frontends = []deployment.FrontendInput{e.Frontend(t, "public", 8001), e.Frontend(t, "authenticated", 8000)}
	id := e.createGroup(t, e.GroupOf(t, "svc", db, e.PlainComponent(t, "web", []int32{8000}, "db")), nil).ID
	w.pass(t)
	w.serve(t, id, "db", "http://db.example.com")
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ web:created+", "components")
	if n := e.count(t, `SELECT b.port FROM ingress_access_tokens k JOIN ingress_backends b ON b.ingress_id = k.ingress_id`); n != 8000 {
		t.Fatalf("port of the ingress of the token = %d, want 8000", n)
	}
}

// The termination of the group releases the frontend of a component with the request.
func TestDeploymentGroupTerminationReleasesTheFrontend(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	component := e.PlainComponent(t, "web", []int32{8000})
	component.Create.Frontends = []deployment.FrontendInput{e.Frontend(t, "public", 8000)}
	id := e.createGroup(t, e.GroupOf(t, "open", component), nil).ID
	w.pass(t)
	if _, err := e.store.TerminateDeploymentGroup(e.admin, id); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	w.pass(t)
	w.check(t, w.ending(t, id), "web", "ending")
	const released = `SELECT count(*) FROM ingresses i JOIN ingress_frontends f ON f.ingress_id = i.id
		WHERE i.desired_state = 'purged' AND f.state = 'releasing'
			AND i.entity_id IN (SELECT deployment_id FROM deployment_group_components WHERE deployment_group_id = $1)`
	if n := e.count(t, released, id.UUID()); n != 1 {
		t.Fatalf("released frontends = %d", n)
	}
	const recorded = `SELECT count(*) FROM transition_history WHERE target_type = 'ingress' AND category = 'desired_state'
		AND from_state IS NULL AND to_state = 'purged' AND actor_type = 'worker'`
	if n := e.count(t, recorded); n != 1 {
		t.Fatalf("recorded releases = %d", n)
	}
}

// A dependent is made once its dependency, of a revision with a health check, has an address and
// is healthy, and the group is ready.
func TestDeploymentGroupWaitsForTheHealthOfADependency(t *testing.T) {
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	id := e.createGroup(t, e.GroupOf(t, "svc", e.PlainComponent(t, "db", []int32{5432}), e.PlainComponent(t, "web", nil, "db")), nil).ID
	w.pass(t)
	dep := w.componentText(t, id, "db", "d.id")
	e.exec(t, `UPDATE deployment_revisions SET health_check_port = 8000, health_check_path = '/health', health_check_interval = 1,
		health_check_max_retries = 3, health_check_initial_delay = 0, health_check_max_wait_time = 5,
		health_check_expected_status_code = 200 WHERE deployment_id = $1`, dep)
	w.serve(t, id, "db", "http://db.example.com")
	// The replica as it is before its first report.
	e.exec(t, `UPDATE replicas SET traffic = 'inactive' WHERE deployment_id = $1`, dep)
	e.exec(t, `UPDATE runtime_objects SET observed_state = NULL, observed_at = NULL WHERE external_kind = 'health_check'`)
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ web:waiting", "components")

	store, err := workerdeployment.New(e.Pool, w.wake, workerdeployment.Collaborators{Sessions: fakeSessions{}}, workerdeployment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	replica := entity.NewID[deployment.ReplicaKind](e.scan(t, `SELECT id FROM replicas WHERE deployment_id = $1`, dep))
	report := func(to session.KernelHealth) {
		reports := map[deployment.ReplicaID]session.KernelHealthReport{replica: {Health: to, At: time.Now()}}
		if err := store.RecordHealth(w.ctx, []deployment.ReplicaID{replica}, reports); err != nil {
			t.Fatal(err)
		}
		w.pass(t)
	}
	report(session.KernelUnhealthy)
	w.check(t, w.components(t, id), "db:created+ web:waiting", "components")
	report(session.KernelHealthy)
	w.check(t, w.components(t, id), "db:created+ web:created+", "components")
	w.serve(t, id, "web", "")
	w.pass(t)
	w.check(t, w.groupState(t, id), "ready", "group")
}
