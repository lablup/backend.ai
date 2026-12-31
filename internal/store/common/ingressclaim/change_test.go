package ingressclaim_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// held is the names and ports the frontend holds, as "group/name" and "group/port".
func (e *env) held(id uuid.UUID) []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.t.Context(), `SELECT h.v FROM (
			SELECT g.name || '/' || c.subdomain AS v FROM ingress_frontend_subdomains c
			JOIN ingress_gateway_groups g ON g.id = c.ingress_gateway_group_id WHERE c.ingress_frontend_id = $1
			UNION ALL
			SELECT g.name || '/' || c.port FROM ingress_frontend_ports c
			JOIN ingress_gateway_groups g ON g.id = c.ingress_gateway_group_id WHERE c.ingress_frontend_id = $1) AS h ORDER BY h.v`, id)
	if err != nil {
		e.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

// previous is the group of the previous address of the frontend, and empty with none.
func (e *env) previous(id uuid.UUID) string {
	e.t.Helper()
	var name string
	if err := e.pool.QueryRow(e.t.Context(), `SELECT COALESCE((SELECT g.name FROM ingress_gateway_groups g
		WHERE g.id = f.previous_ingress_gateway_group_id), '') FROM ingress_frontends f WHERE f.id = $1`, id).Scan(&name); err != nil {
		e.t.Fatal(err)
	}
	return name
}

func (e *env) regroup(in ingressclaim.Regroup) error {
	e.t.Helper()
	return pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error { return e.writer.Regroup(e.t.Context(), tx, in) })
}

func (e *env) setTargetPort(in ingressclaim.TargetPort) error {
	e.t.Helper()
	return pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error { return e.writer.SetTargetPort(e.t.Context(), tx, in) })
}

// frontend creates the frontend of in and returns the move of it to group.
func (e *env) frontend(in ingressclaim.Input, group entity.RuntimeID) ingressclaim.Regroup {
	e.t.Helper()
	id, err := e.create(in)
	if err != nil {
		e.t.Fatal(err)
	}
	return ingressclaim.Regroup{Target: in.Target, Frontend: id, Group: group, Protocol: in.Protocol}
}

func TestRegroup(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	a, b, c := e.group("a"), e.group("b"), e.group("c")
	name := "app"
	in := e.input(a)
	in.Subdomain = &name
	move := e.frontend(in, b)
	applied := func() {
		e.exec(`UPDATE ingress_frontends SET state = 'applied', url = 'https://app.a' WHERE id = $1`, move.Frontend)
	}
	steps := []struct {
		what     string
		to       entity.RuntimeID
		previous string
		held     []string
	}{
		{"first move", b, "a", []string{"a/443", "a/app", "b/443", "b/app"}},
		{"second move keeps the first address", c, "a", []string{"a/443", "a/app", "c/443", "c/app"}},
		{"back to the first address", a, "", []string{"a/443", "a/app"}},
	}
	for _, s := range steps {
		applied()
		move.Group = s.to
		if err := e.regroup(move); err != nil {
			t.Fatalf("%s = %v", s.what, err)
		}
		got := e.address(move.Frontend)
		if got.state != "pending" || got.url == nil || got.subdomain != name || got.port != 443 {
			t.Fatalf("%s: frontend = %+v", s.what, got)
		}
		if previous, held := e.previous(move.Frontend), e.held(move.Frontend); previous != s.previous || !slices.Equal(held, s.held) {
			t.Fatalf("%s: previous %q and held %v, want %q and %v", s.what, previous, held, s.previous, s.held)
		}
	}
	applied()
	if err := e.regroup(move); err != nil || e.address(move.Frontend).state != "applied" {
		t.Fatalf("move to the group it is in = %v, want no change", err)
	}
}

func TestRegroupRefusals(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web, to := e.group("web"), e.group("to")
	denied, narrow, open := e.group("denied"), e.group("narrow"), e.group("open")
	e.exec(`DELETE FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = $1 AND entity_type = 'project'`, denied.UUID)
	e.exec(`UPDATE ingress_gateway_groups SET https_ports = '{443}' WHERE id = $1`, narrow.UUID)
	e.exec(`UPDATE ingress_gateway_groups SET allowed_client_ips = '{}' WHERE id = $1`, open.UUID)

	name, port, tcp := "app", 8443, 2000
	named := e.input(web)
	named.Subdomain = &name
	ported := e.input(web)
	ported.Port = &port
	app := e.input(web)
	app.Protocol, app.Port = ingressclaim.ProtocolTCP, &tcp
	twice := e.input(web)

	move, byName, byPort, byTCP := e.frontend(e.input(web), to), e.frontend(named, to), e.frontend(ported, to), e.frontend(app, open)
	both := e.frontend(twice, to)
	twice.Group = to
	if _, err := e.create(twice); err != nil {
		t.Fatal(err)
	}
	// Other frontends hold the name and the port in the group.
	takenName := e.input(to)
	takenName.Subdomain = &name
	takenPort := e.input(to)
	takenPort.Port = &port
	for _, in := range []ingressclaim.Input{takenName, takenPort} {
		if _, err := e.create(in); err != nil {
			t.Fatal(err)
		}
	}
	releasing := e.frontend(e.input(web), to)
	e.exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, releasing.Frontend)

	cases := map[string]struct {
		move ingressclaim.Regroup
		kind errcode.Kind
	}{
		"group not allowed":       {ingressclaim.Regroup{Target: move.Target, Frontend: move.Frontend, Group: denied, Protocol: move.Protocol}, errcode.InvalidInput},
		"port not in the pool":    {ingressclaim.Regroup{Target: byPort.Target, Frontend: byPort.Frontend, Group: narrow, Protocol: byPort.Protocol}, errcode.InvalidInput},
		"TCP with no client list": {byTCP, errcode.InvalidInput},
		"name in use":             {byName, errcode.Conflict},
		"port in use":             {byPort, errcode.Conflict},
		"backend in the group":    {both, errcode.Conflict},
		"releasing":               {releasing, errcode.Conflict},
		"frontend of another":     {ingressclaim.Regroup{Target: move.Target, Frontend: byName.Frontend, Group: to, Protocol: move.Protocol}, errcode.NotFound},
		"missing frontend":        {ingressclaim.Regroup{Target: move.Target, Frontend: uuid.Must(uuid.NewV7()), Group: to, Protocol: move.Protocol}, errcode.NotFound},
	}
	before := e.rows()
	for what, c := range cases {
		if err := e.regroup(c.move); !errors.Is(err, c.kind) {
			t.Errorf("%s = %v, want %v", what, err, c.kind)
		}
	}
	// A caller that names no field of the group gets none.
	var fields entityext.FieldErrors
	if err := e.regroup(both); errors.As(err, &fields) {
		t.Errorf("backend in the group = fields %v, want none", fields)
	}
	if after := e.rows(); after != before {
		t.Fatalf("rows = %d after refusals, want %d", after, before)
	}
}

func TestSetTargetPort(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web, vpn := e.group("web"), e.group("vpn")
	in := e.input(web)
	id := e.frontend(in, vpn).Frontend
	in.Group = vpn
	releasing, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	eight := 8000
	other := in
	other.TargetPort = &eight
	if _, err := e.create(other); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE ingress_frontends SET state = 'applied'`)
	e.exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, releasing)

	nine, zero := 9000, 0
	change := ingressclaim.TargetPort{Target: in.Target, Frontend: id}
	if err := e.setTargetPort(change); err != nil || e.address(id).state != "applied" {
		t.Fatalf("the port it has = %v, want no change", err)
	}
	cases := map[string]struct {
		frontend uuid.UUID
		target   entity.RuntimeID
		port     *int
		kind     errcode.Kind
	}{
		"port of another backend": {id, in.Target, &eight, errcode.Conflict},
		"releasing":               {releasing, in.Target, &nine, errcode.Conflict},
		"port 0":                  {id, in.Target, &zero, errcode.InvalidInput},
		"session":                 {id, e.target(entity.SessionKind{}.Type()), &nine, errcode.InvalidInput},
		"frontend of another":     {id, e.target(entity.DeploymentKind{}.Type()), &nine, errcode.NotFound},
	}
	for what, c := range cases {
		err := e.setTargetPort(ingressclaim.TargetPort{Target: c.target, Frontend: c.frontend, Port: c.port})
		if !errors.Is(err, c.kind) {
			t.Errorf("%s = %v, want %v", what, err, c.kind)
		}
	}
	before := e.held(id)
	change.Port = &nine
	if err := e.setTargetPort(change); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT b.port FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id WHERE f.id = $1`, id); n != nine {
		t.Fatalf("target port = %d, want %d", n, nine)
	}
	if got, gone := e.address(id).state, e.address(releasing).state; got != "pending" || gone != "releasing" {
		t.Fatalf("states = %s and %s, want pending and releasing", got, gone)
	}
	if !slices.Equal(e.held(id), before) || e.previous(id) != "" {
		t.Fatal("the address changed")
	}
}

func TestDeleteFrontends(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web, vpn := e.group("web"), e.group("vpn")
	move := e.frontend(e.input(web), vpn)
	if err := e.regroup(move); err != nil {
		t.Fatal(err)
	}
	kept := e.frontend(e.input(web), vpn).Frontend
	e.exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, move.Frontend)
	e.exec(`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at) VALUES ((SELECT ingress_id FROM ingress_frontends WHERE id = $1), sha256('t'), now())`, move.Frontend)
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return e.writer.DeleteFrontends(t.Context(), tx, move.Target)
	})
	if err != nil {
		t.Fatal(err)
	}
	// The token is of the ingress, which stays.
	if n := e.count(`SELECT count(*) FROM ingress_access_tokens`); n != 1 || len(e.held(move.Frontend)) != 0 {
		t.Fatalf("tokens = %d and held %v, want the token and nothing held", n, e.held(move.Frontend))
	}
	if n := e.count(`SELECT count(*) FROM ingress_frontends WHERE id = $1`, kept); n != 1 {
		t.Fatal("the frontend of another target is gone")
	}
	// The node of the target goes once its ingresses are deleted.
	err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return e.writer.DeleteIngresses(t.Context(), tx, move.Target.Type, []uuid.UUID{move.Target.UUID})
	})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`DELETE FROM virtual_entities WHERE entity_type = 'deployment' AND entity_id = $1`, move.Target.UUID)
}

func TestAllowed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	use := ingressclaim.Use{Group: group, Domain: e.domain.UUID(), Project: e.project.UUID()}
	check := func(want bool) {
		t.Helper()
		err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
			got, err := e.writer.Allowed(t.Context(), tx, use)
			if got != want {
				t.Errorf("allowed = %v, want %v", got, want)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(true)
	e.exec(`DELETE FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = $1 AND entity_type = 'domain'`, group.UUID)
	check(false)
}

func TestRegroupWithAnotherNameAndPort(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	a, b := e.group("a"), e.group("b")
	held, taken, port := "held", "taken", 8443
	holder := e.input(b)
	holder.Subdomain, holder.Port = &held, &port
	if _, err := e.create(holder); err != nil {
		t.Fatal(err)
	}
	in := e.input(a)
	in.Subdomain = &taken
	move := e.frontend(in, b)
	move.Subdomain, move.Port = &held, &port
	before := e.rows()
	if err := e.regroup(move); !errors.Is(err, errcode.Conflict) || e.rows() != before {
		t.Fatalf("a name in use = %v, rows %d want %d", err, e.rows(), before)
	}
	move.Subdomain = nil
	if err := e.regroup(move); !errors.Is(err, errcode.Conflict) || e.rows() != before {
		t.Fatalf("a strict port in use = %v, rows %d want %d", err, e.rows(), before)
	}
	move.Enforcement = ingressclaim.PortPreferred
	if err := e.regroup(move); err != nil {
		t.Fatal(err)
	}
	var got, previous int
	if err := e.pool.QueryRow(t.Context(), `SELECT port, previous_port FROM ingress_frontends WHERE id = $1`, move.Frontend).Scan(&got, &previous); err != nil {
		t.Fatal(err)
	}
	if got == port || previous != 443 {
		t.Fatalf("port, previous port = %d, %d", got, previous)
	}
}

// A move that waited for another one of the frontend is refused when the frontend went to a
// group it did not lock.
func TestConcurrentRegroup(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	a, b, c := e.group("a"), e.group("b"), e.group("c")
	first := e.frontend(e.input(a), b)
	second := first
	second.Group = c
	err := e.race(race{
		first:  func(tx pgx.Tx) error { return e.writer.Regroup(t.Context(), tx, first) },
		second: func() error { return e.regroup(second) },
	})
	if !errors.Is(err, errcode.Conflict) {
		t.Fatalf("second = %v, want conflict", err)
	}
	if err := e.regroup(second); err != nil || e.previous(second.Frontend) != "a" {
		t.Fatalf("second again = %v", err)
	}
}

// A move waits for a writer of its old group before it locks the frontend, so the writer updates
// the frontends of the group with no deadlock.
func TestRegroupWaitsForTheOldGroup(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	a, b := e.group("a"), e.group("b")
	move := e.frontend(e.input(a), b)
	run := func(sql string) func(pgx.Tx) error {
		return func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), sql, a.UUID)
			return err
		}
	}
	err := e.race(race{
		first:  run(`SELECT 1 FROM ingress_gateway_groups WHERE id = $1 FOR UPDATE`),
		second: func() error { return e.regroup(move) },
		then:   run(`UPDATE ingress_frontends SET changed_at = now() WHERE ingress_gateway_group_id = $1`),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The frontends of a target are locked in the order of their ids, so that a writer that locks
// them in that order does not deadlock with their removal.
func TestDeleteFrontendsInTheOrderOfTheirIDs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	// The frontend with the lower id is after the other one in the indexes and in the table.
	other, a := e.group("other"), e.group("a")
	in := e.input(a)
	low, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Group = other
	high, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	e.rewrite(low, e.group("third"), a)
	lock := func(id uuid.UUID) func(pgx.Tx) error {
		return func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), `SELECT FROM ingress_frontends WHERE id = $1 FOR UPDATE`, id)
			return err
		}
	}
	err = e.race(race{
		first: lock(low),
		second: func() error {
			return dbtest.InTx(t, e.pool, func(tx pgx.Tx) error { return e.writer.DeleteFrontends(t.Context(), tx, in.Target) })
		},
		then: lock(high),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// rewrite moves the frontend to another group and back, which puts its row and its index
// entries after those written before.
func (e *env) rewrite(id uuid.UUID, through, group entity.RuntimeID) {
	e.t.Helper()
	err := dbtest.InTx(e.t, e.pool, func(tx pgx.Tx) error {
		for _, g := range []entity.RuntimeID{through, group} {
			if _, err := tx.Exec(e.t.Context(), `UPDATE ingress_frontends SET ingress_gateway_group_id = $2 WHERE id = $1`, id, g.UUID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

// A port whose addresses were all released keeps its backend, so another cannot move to it.
func TestSetTargetPortToAPortWithNoAddress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	in := e.input(e.group("web"))
	id, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	eight := 8000
	in.TargetPort = &eight
	gone, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	change := ingressclaim.TargetPort{Target: in.Target, Frontend: id, Port: &eight}
	if err := e.setTargetPort(change); !errors.Is(err, errcode.Conflict) || strings.Contains(err.Error(), "no address") {
		t.Errorf("the port of a backend with a frontend = %v, want its conflict", err)
	}
	e.exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, gone)
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		_, err := e.writer.RemoveReleased(t.Context(), tx, gone, running{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.setTargetPort(change); !errors.Is(err, errcode.Conflict) || !strings.Contains(err.Error(), "no address") {
		t.Errorf("the port with no address = %v, want the conflict that says so", err)
	}
}
