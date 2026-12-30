package workersession_test

import (
	"bytes"
	"encoding/base64"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// KernelRequests of a replica of a component carry the URL and the token of each component it
// depends on, and nothing keeps the token. The URL is one of the ingress of the token: the
// authenticated one before the public one, never a releasing one nor one of another ingress.
func TestKernelRequestsCarryTheEnvironOfTheDependencies(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "component")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})

	secrets, err := secretcol.Config{
		WriteProviderType: secret.ProviderConfig,
		ConfigProvider: &secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{
			"v1": base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize))}},
	}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	col, err := secretcol.NewRowBound(secrets, schema.DeploymentGroupDependenciesToken)
	if err != nil {
		t.Fatal(err)
	}
	dependency := uuid.Must(uuid.NewV7())
	stored, err := col.EncryptFor(t.Context(), dependency, "plain-access-token")
	if err != nil {
		t.Fatal(err)
	}
	dep, target, replica := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	group, from, to := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	accessToken := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count, strategy, strategy_settings)
			VALUES (@id, 'db', @owner, @project, @domain, @rg, 'ready', 'ready', now(), now(), 1, 'rolling', '{}')`,
			pgx.NamedArgs{"id": target, "owner": e.User, "project": e.Project, "domain": e.Domain, "rg": e.GroupA})
		e.Exec(tx, `INSERT INTO ingress_gateway_groups (name, purpose, network) VALUES ('retired', 'authenticated', 'internal')`, nil)
		backend := pgx.NamedArgs{"backend": uuid.Must(uuid.NewV7()), "target": target}
		e.Exec(tx, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', @target) RETURNING id, entity_type, entity_id)
			INSERT INTO ingress_backends (id, entity_type, entity_id, port, ingress_id) SELECT @backend::uuid, entity_type, entity_id, 8000, id FROM i`, backend)
		e.Exec(tx, `INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state, url)
			SELECT (SELECT ingress_id FROM ingress_backends WHERE id = @backend), g.id, f.subdomain, 443, f.state, 'https://' || f.subdomain
			FROM (VALUES ('public', true, 'public', 'applied'), ('authenticated', true, 'authenticated', 'applied'),
				('authenticated', false, 'releasing', 'releasing')) AS f(purpose, is_default, subdomain, state)
			JOIN ingress_gateway_groups g ON g.purpose = f.purpose AND g.is_default = f.is_default`, backend)
		e.Exec(tx, `INSERT INTO deployment_group_components (id, deployment_group_id, name, kind, deployment_id, spec, state)
			VALUES (@from, @group, 'web', 'deployment', @dep, '{}', 'created'), (@to, @group, 'main-db', 'deployment', @target, '{}', 'created')`,
			pgx.NamedArgs{"from": from, "to": to, "group": group, "dep": dep, "target": target})
		e.Exec(tx, `INSERT INTO ingress_access_tokens (id, ingress_id, token_hash)
			SELECT @access, ingress_id, sha256('secret') FROM ingress_backends WHERE id = @backend`,
			pgx.NamedArgs{"access": accessToken, "backend": backend["backend"]})
		e.Exec(tx, `INSERT INTO deployment_group_dependencies (id, component_id, depends_on_component_id, access_token_id, token) VALUES (@id, @from, @to, @access, @token)`,
			pgx.NamedArgs{"id": dependency, "from": from, "to": to, "access": accessToken, "token": stored})
		e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, state, state_changed_at) VALUES (@replica, @dep, gen_random_uuid(), 'running', now())`,
			pgx.NamedArgs{"replica": replica, "dep": dep})
		e.Exec(tx, `UPDATE sessions SET replica_id = @replica WHERE id = @session`, pgx.NamedArgs{"replica": replica, "session": id})
	})

	wake, err := wakeup.New(e.Pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := workersession.New(e.Pool, wake, secrets, workersession.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previous)

	check := func(name, wantURL, wantToken string) {
		t.Helper()
		got, err := store.KernelRequests(t.Context(), []entity.SessionID{sid(id)})
		if err != nil || len(got) != 1 {
			t.Fatalf("requests = %+v, %v, want one", got, err)
		}
		url, token := got[0].Environ["BACKENDAI_COMPONENT_MAIN_DB_URL"], got[0].Environ["BACKENDAI_COMPONENT_MAIN_DB_TOKEN"]
		if url != wantURL || token != wantToken {
			t.Errorf("%s: URL and token = %q, %q, want %q, %q", name, url, token, wantURL, wantToken)
		}
	}
	check("both groups have an address", "https://authenticated", "plain-access-token")
	var kept int
	err = e.Pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM kernel_group_environ k WHERE k::text LIKE '%plain-access-token%')
		+ (SELECT count(*) FROM deployment_revisions r WHERE r::text LIKE '%plain-access-token%')
		+ (SELECT count(*) FROM deployment_group_dependencies d WHERE d::text LIKE '%plain-access-token%')`).Scan(&kept)
	if err != nil || kept != 0 {
		t.Fatalf("rows with the token = %d, %v", kept, err)
	}
	if strings.Contains(logs.String(), "plain-access-token") {
		t.Fatal("the token is in the log")
	}

	// A port before that of the token gets an ingress with an address.
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', @target) RETURNING id, entity_type, entity_id),
			b AS (INSERT INTO ingress_backends (entity_type, entity_id, port, ingress_id) SELECT entity_type, entity_id, 7000, id FROM i)
			INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state, url)
			SELECT i.id, g.id, 'first', 443, 'applied', 'https://first' FROM i, ingress_gateway_groups g
			WHERE g.purpose = 'authenticated' AND g.is_default`, pgx.NamedArgs{"target": target})
	})
	check("the first port has another ingress", "https://authenticated", "plain-access-token")

	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE ingress_frontends SET url = NULL
			WHERE ingress_id = (SELECT ingress_id FROM ingress_access_tokens WHERE id = @access)`, pgx.NamedArgs{"access": accessToken})
	})
	check("the ingress of the token has no address", "", "")

	// The warning is at the move to creating alone, with ids and no token.
	var ingress uuid.UUID
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET state = 'preparing', desired_state = 'running' WHERE id = @session`, pgx.NamedArgs{"session": id})
		e.Exec(tx, `UPDATE kernels SET state = 'prepared' WHERE session_id = @session`, pgx.NamedArgs{"session": id})
		if err := tx.QueryRow(t.Context(), `SELECT ingress_id FROM ingress_access_tokens WHERE id = $1`, accessToken).Scan(&ingress); err != nil {
			t.Fatal(err)
		}
	})
	logs.Reset()
	create := session.Transition{Phase: session.PhaseCreate, From: session.StatePreparing, Desired: session.DesiredRunning, To: session.StateCreating}
	if got, err := store.Apply(workerCtx(t), create, []entity.SessionID{sid(id)}, 0); err != nil || len(got.Moved) != 1 {
		t.Fatalf("create = %+v, %v, want one moved", got, err)
	}
	check("asked again", "", "")
	check("asked again", "", "")
	lines := logs.String()
	if strings.Count(lines, "level=WARN") != 1 || !strings.Contains(lines, "dependency_id="+dependency.String()+" ingress_id="+ingress.String()) {
		t.Errorf("log = %q, want one warning with the ids", lines)
	}
	if strings.Contains(lines, "plain-access-token") || strings.Contains(lines, stored) {
		t.Error("the token is in the log")
	}

	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE ingress_frontends SET url = 'https://' || subdomain`, nil)
	})
	check("the address is back", "https://authenticated", "plain-access-token")

	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `DELETE FROM ingress_access_tokens WHERE id = @access`, pgx.NamedArgs{"access": accessToken})
	})
	check("no token", "", "")
}
