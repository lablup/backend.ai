package ingressclaim_test

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/ruletest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

type env struct {
	t       *testing.T
	pool    *pgxpool.Pool
	writer  *ingressclaim.Writer
	domain  entity.DomainID
	project entity.ProjectID
	// user owns the deployments and sessions of target.
	user entity.UserID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	writer, err := ingressclaim.New(ruletest.IngressRules(), ingressclaim.Options{})
	if err != nil {
		t.Fatal(err)
	}
	domain := seed.NewDomain(t, pool, seed.Domain{})
	return &env{
		t: t, pool: pool, writer: writer,
		domain:  domain,
		project: seed.NewProject(t, pool, seed.Project{Domain: domain}),
		user:    seed.NewUser(t, pool, seed.User{Domain: domain}),
	}
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.t.Context(), sql, args...); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
}

func (e *env) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// group makes a group with a TCP pool of 2000 and 2001, an HTTPS pool of 443, 8443 and 9443 and
// one allowed client network, and allows the domain and the project of the env.
func (e *env) group(name string) entity.RuntimeID {
	e.t.Helper()
	id := entity.RuntimeID{Type: "ingress_gateway_group"}
	err := dbtest.InTx(e.t, e.pool, func(tx pgx.Tx) error {
		ctx := e.t.Context()
		if err := tx.QueryRow(ctx, `INSERT INTO ingress_gateway_groups (name, purpose, network, https_ports, tcp_ports, allowed_client_ips)
			VALUES ($1, 'authenticated', 'external', '{443,8443,9443}', '{2001,2000}', $2) RETURNING id`,
			name, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}).Scan(&id.UUID); err != nil {
			return err
		}
		global := entity.RuntimeID{Type: "global"}
		if err := tx.QueryRow(ctx, `SELECT id FROM global_entities WHERE name = 'global'`).Scan(&global.UUID); err != nil {
			return err
		}
		return graph.New().ProvisionIn(ctx, tx, id, []entity.RuntimeID{global})
	})
	if err != nil {
		e.t.Fatal(err)
	}
	e.allow(id, e.domain.Runtime())
	e.allow(id, e.project.Runtime())
	return id
}

func (e *env) allow(group, holder entity.RuntimeID) {
	e.t.Helper()
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id) VALUES ($1, $2, $3)`,
		group.UUID, string(holder.Type), holder.UUID)
}

// target inserts the row of a session or a deployment of the project and the user and its graph
// node. The row names no resource group.
func (e *env) target(kind entity.Type) entity.RuntimeID {
	e.t.Helper()
	id := entity.RuntimeID{Type: kind, UUID: uuid.Must(uuid.NewV7())}
	err := dbtest.InTx(e.t, e.pool, func(tx pgx.Tx) error {
		ctx := e.t.Context()
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		var err error
		if kind == (entity.SessionKind{}).Type() {
			_, err = tx.Exec(ctx, `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
				VALUES ($1, 's-' || gen_random_uuid(), 'interactive', 0, 1, gen_random_uuid(), $2, $3, 'running', 'strict', '{}', 'running', now(), now())`, id.UUID, e.project.UUID(), e.user.UUID())
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count)
				VALUES ($1, 'd-' || gen_random_uuid(), $4, $2, $3, gen_random_uuid(), 'ready', 'ready', now(), now(), 1)`, id.UUID, e.project.UUID(), e.domain.UUID(), e.user.UUID())
		}
		if err != nil {
			return err
		}
		return graph.New().ProvisionIn(ctx, tx, id, []entity.RuntimeID{e.project.Runtime()})
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// input is an HTTP app of a new deployment in the group.
func (e *env) input(group entity.RuntimeID) ingressclaim.Input {
	e.t.Helper()
	return ingressclaim.Input{Target: e.target(entity.DeploymentKind{}.Type()), Group: group, Protocol: ingressclaim.ProtocolHTTP}
}

func (e *env) create(in ingressclaim.Input) (uuid.UUID, error) {
	e.t.Helper()
	return dbtest.InTxValue(e.t, e.pool, func(tx pgx.Tx) (uuid.UUID, error) {
		return e.writer.Create(e.t.Context(), tx, in)
	})
}

type address struct {
	subdomain string
	port      int
	state     string
	url       *string
}

func (e *env) address(id uuid.UUID) address {
	e.t.Helper()
	var a address
	if err := e.pool.QueryRow(e.t.Context(), `SELECT subdomain, port, state, url FROM ingress_frontends WHERE id = $1`, id).
		Scan(&a.subdomain, &a.port, &a.state, &a.url); err != nil {
		e.t.Fatal(err)
	}
	return a
}

// rows is the number of backends, frontends, held names and held ports.
func (e *env) rows() int {
	e.t.Helper()
	return e.count(`SELECT (SELECT count(*) FROM ingress_backends) + (SELECT count(*) FROM ingress_frontends)
		+ (SELECT count(*) FROM ingress_frontend_subdomains) + (SELECT count(*) FROM ingress_frontend_ports)`)
}

func TestCreateAssignsTheNameAndPort(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group, other := e.group("web"), e.group("vpn")
	in := e.input(group)
	id, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	want := address{subdomain: strings.ReplaceAll(id.String(), "-", ""), port: 443, state: "pending"}
	if got := e.address(id); got != want {
		t.Fatalf("frontend = %+v, want %+v", got, want)
	}
	// A second app of port 443 shares it.
	if _, err := e.create(e.input(group)); err != nil {
		t.Fatal(err)
	}
	// The backend is used again for another group, and takes one frontend in each.
	in.Group = other
	if _, err := e.create(in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.create(in); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("second frontend of the backend in the group = %v, want conflict", err)
	}
	if n := e.count(`SELECT count(*) FROM ingress_backends WHERE entity_id = $1`, in.Target.UUID); n != 1 {
		t.Fatalf("backends = %d, want 1", n)
	}

	app := "jupyter"
	session := ingressclaim.Input{Target: e.target(entity.SessionKind{}.Type()), AppName: &app, Group: group, Protocol: ingressclaim.ProtocolTCP}
	id, err = e.create(session)
	if err != nil || e.address(id).port != 2000 {
		t.Fatalf("TCP app of a session = %v, want the lowest port of the pool", err)
	}
}

func TestCreateInAPersonalProject(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	user := seed.NewUser(t, e.pool, seed.User{Domain: e.domain})
	e.exec(`UPDATE projects SET type = 'personal', creator_id = $2 WHERE id = $1`, e.project.UUID(), user.UUID())
	if _, err := e.create(e.input(group)); err != nil {
		t.Fatal(err)
	}
}

func TestPorts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	for _, protocol := range []struct {
		name        ingressclaim.Protocol
		first, next int
	}{{ingressclaim.ProtocolTCP, 2000, 2001}, {ingressclaim.ProtocolHTTP, 8443, 9443}} {
		ask := func(enforcement ingressclaim.PortEnforcement) (uuid.UUID, error) {
			in := e.input(group)
			in.Protocol, in.Port, in.Enforcement = protocol.name, &protocol.first, enforcement
			return e.create(in)
		}
		if _, err := ask(""); err != nil {
			t.Fatal(err)
		}
		before := e.rows()
		if _, err := ask(ingressclaim.PortStrict); !errors.Is(err, errcode.Conflict) {
			t.Fatalf("%s strict = %v, want conflict", protocol.name, err)
		}
		if after := e.rows(); after != before {
			t.Fatalf("%s: rows %d after a failure, want %d", protocol.name, after, before)
		}
		id, err := ask(ingressclaim.PortPreferred)
		if err != nil || e.address(id).port != protocol.next {
			t.Fatalf("%s preferred = %v, want port %d", protocol.name, err, protocol.next)
		}
		if _, err := ask(ingressclaim.PortPreferred); !errors.Is(err, errcode.Conflict) {
			t.Fatalf("%s preferred with no free port = %v, want conflict", protocol.name, err)
		}
		outside := 3000
		in := e.input(group)
		in.Protocol, in.Port, in.Enforcement = protocol.name, &outside, ingressclaim.PortPreferred
		if _, err := e.create(in); !errors.Is(err, errcode.InvalidInput) {
			t.Fatalf("%s port outside the pool = %v, want invalid input", protocol.name, err)
		}
	}
}

// With WholePath a conflict names Path itself, not a field under it.
func TestAConflictNamesTheWholePath(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	name := "taken"
	in := e.input(group)
	in.Subdomain = &name
	if _, err := e.create(in); err != nil {
		t.Fatal(err)
	}
	const preset = "initial_revision.revision_preset_id"
	again := e.input(group)
	again.Subdomain, again.Path, again.WholePath = &name, preset, true
	_, err := e.create(again)
	var fields entityext.FieldErrors
	if !errors.Is(err, errcode.Conflict) || !errors.As(err, &fields) || fields[0].Path != preset {
		t.Fatalf("fields = %+v, %v", fields, err)
	}
}

func TestRefusals(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	domainOnly, projectOnly, open := e.group("domain-only"), e.group("project-only"), e.group("open")
	e.exec(`DELETE FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = $1 AND entity_type = 'project'`, domainOnly.UUID)
	e.exec(`DELETE FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = $1 AND entity_type = 'domain'`, projectOnly.UUID)
	e.exec(`UPDATE ingress_gateway_groups SET allowed_client_ips = '{}' WHERE id = $1`, open.UUID)
	badName := "Bad_Name"
	cases := map[string]func(*ingressclaim.Input){
		"domain only":              func(in *ingressclaim.Input) { in.Group = domainOnly },
		"project only":             func(in *ingressclaim.Input) { in.Group = projectOnly },
		"missing group":            func(in *ingressclaim.Input) { in.Group.UUID = uuid.Must(uuid.NewV7()) },
		"TCP with no client list":  func(in *ingressclaim.Input) { in.Group, in.Protocol = open, ingressclaim.ProtocolTCP },
		"name format":              func(in *ingressclaim.Input) { in.Subdomain = &badName },
		"unknown protocol":         func(in *ingressclaim.Input) { in.Protocol = "" },
		"unknown port enforcement": func(in *ingressclaim.Input) { in.Enforcement = "any" },
	}
	for name, change := range cases {
		in := e.input(group)
		change(&in)
		if _, err := e.create(in); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s = %v, want invalid input", name, err)
		}
	}
	if n := e.rows(); n != 0 {
		t.Fatalf("rows = %d after refusals, want 0", n)
	}
}

func TestTargetPortsHaveTheirOwnBackends(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	in := e.input(e.group("web"))
	other := e.group("vpn")
	// The bounds of a target port, then two ports between them in another group.
	for _, group := range []struct {
		id    entity.RuntimeID
		ports []int
	}{{in.Group, []int{1, 65535}}, {other, []int{8000, 9000}}} {
		for _, port := range group.ports {
			in.Group, in.TargetPort = group.id, &port
			// A backend takes one frontend in a group, so two ports are two backends.
			if _, err := e.create(in); err != nil {
				t.Fatalf("target port %d = %v", port, err)
			}
		}
	}
	if n := e.count(`SELECT count(DISTINCT id) FROM ingress_backends WHERE entity_id = $1`, in.Target.UUID); n != 4 {
		t.Fatalf("backends = %d, want 4", n)
	}
}

func TestHTTPNeedsNoClientList(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	e.exec(`UPDATE ingress_gateway_groups SET allowed_client_ips = '{}' WHERE id = $1`, group.UUID)
	if _, err := e.create(e.input(group)); err != nil {
		t.Fatal(err)
	}
}

func TestBackendOfTheTarget(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	session, deployment := e.target(entity.SessionKind{}.Type()), e.target(entity.DeploymentKind{}.Type())
	project := e.project.Runtime()
	app, empty := "jupyter", ""
	longest, tooLong := strings.Repeat("a", 64), strings.Repeat("a", 65)
	zero, over, wrapping := 0, 65536, 1<<32+80
	cases := map[string]ingressclaim.Input{
		"session with no app name":  {Target: session},
		"deployment with an app":    {Target: deployment, AppName: &app},
		"not a session, deployment": {Target: project},
		"empty app name":            {Target: session, AppName: &empty},
		"app name of 65":            {Target: session, AppName: &tooLong},
		"target port 0":             {Target: deployment, TargetPort: &zero},
		"target port 65536":         {Target: deployment, TargetPort: &over},
		"target port over 32 bits":  {Target: deployment, TargetPort: &wrapping},
	}
	for name, in := range cases {
		in.Group, in.Protocol = group, ingressclaim.ProtocolHTTP
		if _, err := e.create(in); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s = %v, want invalid input", name, err)
		}
	}
	if n := e.rows(); n != 0 {
		t.Fatalf("rows = %d after refusals, want 0", n)
	}
	in := ingressclaim.Input{Target: session, AppName: &longest, Group: group, Protocol: ingressclaim.ProtocolHTTP}
	if _, err := e.create(in); err != nil {
		t.Fatalf("app name of 64 = %v", err)
	}
}

// The name and port a frontend keeps until the worker closes its previous address are in use.
func TestPreviousAddressIsInUse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	name, port := "app", 2000
	in := e.input(group)
	in.Protocol, in.Subdomain, in.Port = ingressclaim.ProtocolTCP, &name, &port
	id, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	err = dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		for _, sql := range []string{
			`INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT ingress_gateway_group_id, 'moved', id FROM ingress_frontends WHERE id = $1`,
			`INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT ingress_gateway_group_id, 2001, id FROM ingress_frontends WHERE id = $1`,
			`UPDATE ingress_frontends SET previous_ingress_gateway_group_id = ingress_gateway_group_id, previous_subdomain = subdomain, previous_port = port, subdomain = 'moved', port = 2001 WHERE id = $1`,
		} {
			if _, err := tx.Exec(t.Context(), sql, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	named := e.input(group)
	named.Subdomain = &name
	ported := e.input(group)
	ported.Protocol, ported.Port = ingressclaim.ProtocolTCP, &port
	for what, in := range map[string]ingressclaim.Input{"previous name": named, "previous port": ported} {
		if _, err := e.create(in); !errors.Is(err, errcode.Conflict) {
			t.Errorf("%s = %v, want conflict", what, err)
		}
	}
}

// An assigned name that is taken is assigned again, as many times as the options say.
func TestAssignedNameIsAssignedAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	// The trigger drops the first `skip` claims of a name, as a taken name does.
	e.exec(`CREATE SEQUENCE claims`)
	e.exec(`CREATE TABLE skip (n integer)`)
	e.exec(`INSERT INTO skip VALUES (2)`)
	e.exec(`CREATE FUNCTION drop_claim() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN IF nextval('claims') <= (SELECT n FROM skip) THEN RETURN NULL; END IF; RETURN NEW; END $$`)
	e.exec(`CREATE TRIGGER drop_claim BEFORE INSERT ON ingress_frontend_subdomains FOR EACH ROW EXECUTE FUNCTION drop_claim()`)
	id, err := e.create(e.input(group))
	if err != nil || e.address(id).subdomain != strings.ReplaceAll(id.String(), "-", "") {
		t.Fatalf("create after two taken names = %v", err)
	}
	if n := e.count(`SELECT count(*) FROM ingress_frontends`); n != 1 {
		t.Fatalf("frontends = %d, want 1", n)
	}
	e.exec(`UPDATE skip SET n = 1000`)
	if _, err := e.create(e.input(group)); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("create with every name taken = %v, want conflict", err)
	}
}

// race runs second while the transaction of first is open and waiting on it, runs then in that
// transaction when it is set, commits it and returns the error of second.
type race struct {
	first  func(pgx.Tx) error
	second func() error
	then   func(pgx.Tx) error
}

func (e *env) race(r race) error {
	e.t.Helper()
	ctx := e.t.Context()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := r.first(tx); err != nil {
		e.t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.second() }()
	for e.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 0 {
		select {
		case err := <-done:
			e.t.Fatalf("second did not wait for first: %v", err)
		case <-ctx.Done():
			e.t.Fatal(ctx.Err())
		default:
		}
	}
	if r.then != nil {
		if err := r.then(tx); err != nil {
			e.t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		e.t.Fatal(err)
	}
	return <-done
}

func TestConcurrentCreates(t *testing.T) {
	t.Parallel()
	name, port := "app", 2000
	cases := []struct {
		what    string
		change  func(*ingressclaim.Input)
		refused bool
		ports   []int
	}{
		{"same name", func(in *ingressclaim.Input) { in.Subdomain = &name }, true, []int{2000}},
		{"same strict port", func(in *ingressclaim.Input) { in.Port = &port }, true, []int{2000}},
		{"same preferred port", func(in *ingressclaim.Input) { in.Port, in.Enforcement = &port, ingressclaim.PortPreferred }, false, []int{2000, 2001}},
		{"no port", func(*ingressclaim.Input) {}, false, []int{2000, 2001}},
	}
	for _, c := range cases {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			group := e.group("web")
			first, second := e.input(group), e.input(group)
			for _, in := range []*ingressclaim.Input{&first, &second} {
				in.Protocol = ingressclaim.ProtocolTCP
				c.change(in)
			}
			err := e.race(race{
				first:  func(tx pgx.Tx) error { _, err := e.writer.Create(t.Context(), tx, first); return err },
				second: func() error { _, err := e.create(second); return err },
			})
			if c.refused != errors.Is(err, errcode.Conflict) || (!c.refused && err != nil) {
				t.Fatalf("second = %v, refused %v", err, c.refused)
			}
			rows, err := e.pool.Query(t.Context(), `SELECT port FROM ingress_frontends ORDER BY port`)
			if err != nil {
				t.Fatal(err)
			}
			ports, err := pgx.CollectRows(rows, pgx.RowTo[int])
			if err != nil || !slices.Equal(ports, c.ports) {
				t.Fatalf("ports = %v, %v; want %v", ports, err, c.ports)
			}
		})
	}
}

// A change of the execution environment of a resource group counts its frontends under the row
// lock of the group, so a claim holds that row until it commits.
func TestCreateHoldsTheResourceGroupOfTheTarget(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	for _, kind := range []entity.Type{entity.DeploymentKind{}.Type(), entity.SessionKind{}.Type()} {
		in := ingressclaim.Input{Target: e.target(kind), Group: group, Protocol: ingressclaim.ProtocolHTTP}
		if kind == (entity.SessionKind{}).Type() {
			app := "web"
			in.AppName = &app
		}
		var profile, resourceGroup uuid.UUID
		if err := e.pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp-"+string(kind)).Scan(&profile); err != nil {
			t.Fatal(err)
		}
		if err := e.pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, is_default, scheduling_profile_id) VALUES ($1, false, $2) RETURNING id`, "rg-"+string(kind), profile).Scan(&resourceGroup); err != nil {
			t.Fatal(err)
		}
		err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), `UPDATE `+map[entity.Type]string{
				entity.DeploymentKind{}.Type(): "deployments", entity.SessionKind{}.Type(): "sessions",
			}[kind]+` SET resource_group_id = $1 WHERE id = $2`, resourceGroup, in.Target.UUID)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		err = dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
			if _, err := e.writer.Create(t.Context(), tx, in); err != nil {
				return err
			}
			_, locked := e.pool.Exec(t.Context(), `SELECT 1 FROM resource_groups WHERE id = $1 FOR NO KEY UPDATE NOWAIT`, resourceGroup)
			var held *pgconn.PgError
			if !errors.As(locked, &held) || held.Code != "55P03" {
				t.Errorf("%s: lock of the group during the claim = %v, want not available", kind, locked)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
