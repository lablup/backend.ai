package ingressgatewaygroupstore_test

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func (e *env) create(t *testing.T, in ingressgatewaygroup.CreateInput) ingressgatewaygroup.IngressGatewayGroup {
	t.Helper()
	v, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// frontend is a frontend the test writes itself: the API that makes one does not exist yet.
type frontend struct {
	group    ingressgatewaygroupid.IngressGatewayGroupID
	port     int
	state    string
	previous *ingressgatewaygroupid.IngressGatewayGroupID
}

// insertFrontend writes a frontend of a new deployment with its name and port claims in tx.
func insertFrontend(ctx context.Context, tx pgx.Tx, f frontend) (uuid.UUID, error) {
	id, deployment, backend := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	name := id.String()
	if _, err := tx.Exec(ctx, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('deployment', $1)`, deployment); err != nil {
		return id, err
	}
	if _, err := tx.Exec(ctx, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $2) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (id, entity_type, entity_id, ingress_id) SELECT $1::uuid, entity_type, entity_id, id FROM i`, backend, deployment); err != nil {
		return id, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port, url, state, failure_reason, changed_at)
VALUES ($1, (SELECT ingress_id FROM ingress_backends WHERE id = $2), $3, $4, $5, 'https://old', $6::varchar, CASE WHEN $6::varchar = 'failed' THEN 'no domain' END, 'epoch')`,
		id, backend, f.group.UUID(), name, f.port, f.state); err != nil {
		return id, err
	}
	claims := []ingressgatewaygroupid.IngressGatewayGroupID{f.group}
	if f.previous != nil {
		claims = append(claims, *f.previous)
		if _, err := tx.Exec(ctx, `UPDATE ingress_frontends SET previous_ingress_gateway_group_id = $2, previous_subdomain = $3, previous_port = $4 WHERE id = $1`,
			id, f.previous.UUID(), name, f.port); err != nil {
			return id, err
		}
	}
	for _, g := range claims {
		if _, err := tx.Exec(ctx, `INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) VALUES ($1, $2, $3)`, g.UUID(), name, id); err != nil {
			return id, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) VALUES ($1, $2, $3)`, g.UUID(), f.port, id); err != nil {
			return id, err
		}
	}
	return id, nil
}

func (e *env) frontend(t *testing.T, f frontend) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) (err error) {
		id, err = insertFrontend(t.Context(), tx, f)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// states is the state of each frontend, with `untouched` for one the update left as written and
// the values it must keep or drop checked.
func (e *env) states(t *testing.T, ids ...uuid.UUID) []string {
	t.Helper()
	out := make([]string, len(ids))
	for i, id := range ids {
		var state, url string
		var reason *string
		var changed bool
		err := e.pool.QueryRow(t.Context(), `SELECT state, url, failure_reason, changed_at > 'epoch' FROM ingress_frontends WHERE id = $1`, id).
			Scan(&state, &url, &reason, &changed)
		if err != nil {
			t.Fatal(err)
		}
		if url != "https://old" || (changed && reason != nil) {
			t.Errorf("frontend %s: url = %q, failure reason = %v", id, url, reason)
		}
		if !changed {
			state = "untouched"
		}
		out[i] = state
	}
	return out
}

func (e *env) reset(t *testing.T) {
	t.Helper()
	e.exec(t, `UPDATE ingress_frontends SET changed_at = 'epoch', state = CASE WHEN state = 'releasing' THEN state ELSE 'applied' END`)
}

// pooled is the input of a group with a domain, a pool and an allowed network.
func pooled(name string) ingressgatewaygroup.CreateInput {
	domain := name + ".example.com"
	in := input(name)
	in.WildcardDomain = &domain
	in.Ports = ingressgatewaygroup.PortPool{HTTPS: []int{443, 8443}, TCP: []int{30000, 30001}}
	in.AllowedClientIPs = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	return in
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	group := e.create(t, pooled("web"))

	got, err := e.store.Update(e.admin, group.ID, ingressgatewaygroup.UpdateInput{})
	if err != nil || !reflect.DeepEqual(got, group) {
		t.Fatalf("an empty update = %+v, %v, want %+v", got, err, group)
	}

	name, network, domain := "renamed", ingressgatewaygroup.NetworkInternal, "other.example.com"
	ips := []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")}
	got, err = e.store.Update(e.admin, group.ID, ingressgatewaygroup.UpdateInput{
		Name: &name, Network: &network, WildcardDomain: patch.Set(domain),
		HTTPSPorts: &[]int{9443}, TCPPorts: &[]int{31000}, AllowedClientIPs: &ips,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := group
	want.Name, want.Network, want.WildcardDomain, want.AllowedClientIPs = name, network, &domain, ips
	want.Ports = ingressgatewaygroup.PortPool{HTTPS: []int{9443}, TCP: []int{31000}}
	want.UpdatedAt = got.UpdatedAt
	if !reflect.DeepEqual(got, want) || !got.UpdatedAt.After(group.UpdatedAt) {
		t.Fatalf("Update = %+v, want %+v", got, want)
	}
	if read, err := e.store.Get(e.admin, group.ID); err != nil || !reflect.DeepEqual(read, want) {
		t.Fatalf("Get = %+v, %v", read, err)
	}

	got, err = e.store.Update(e.admin, group.ID, ingressgatewaygroup.UpdateInput{
		WildcardDomain: patch.Null[string](), HTTPSPorts: &[]int{}, TCPPorts: &[]int{}, AllowedClientIPs: &[]netip.Prefix{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != name || got.WildcardDomain != nil || len(got.Ports.HTTPS)+len(got.Ports.TCP)+len(got.AllowedClientIPs) != 0 {
		t.Fatalf("a clearing update = %+v", got)
	}
}

func TestUpdateRefused(t *testing.T) {
	e := newEnv(t)
	in := pooled("web")
	in.IsDefault = true
	group := e.create(t, in)
	other := e.create(t, pooled("other"))
	d := seed.NewDomain(t, e.pool, seed.Domain{})
	reader := seed.NewUser(t, e.pool, seed.User{Domain: d})
	seed.NewRole(t, e.pool, seed.Role{Scope: d.Runtime(), Grants: readGroup(), Users: []entity.UserID{reader}})
	e.allow(t, allow{group: group.ID, holder: d.Runtime()})

	name, no := "other", false
	for _, c := range []struct {
		step string
		in   ingressgatewaygroup.UpdateInput
		want errcode.Kind
	}{
		{"the name of another group", ingressgatewaygroup.UpdateInput{Name: &name}, errcode.Conflict},
		{"the domain of another group", ingressgatewaygroup.UpdateInput{WildcardDomain: patch.Set(*other.WildcardDomain)}, errcode.Conflict},
		{"unset the default", ingressgatewaygroup.UpdateInput{IsDefault: &no}, errcode.Conflict},
		{"a port of the other list", ingressgatewaygroup.UpdateInput{TCPPorts: &[]int{8443}}, errcode.InvalidInput},
		{"443 as a TCP port", ingressgatewaygroup.UpdateInput{TCPPorts: &[]int{443}}, errcode.InvalidInput},
	} {
		if _, err := e.store.Update(e.admin, group.ID, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s = %v, want %v", c.step, err, c.want)
		}
	}
	if _, err := e.store.Update(userCtx(reader, rbac.User), group.ID, ingressgatewaygroup.UpdateInput{Name: &name}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("an update by a user who reads the group = %v, want Forbidden", err)
	}
	if got, err := e.store.Get(e.admin, group.ID); err != nil || !reflect.DeepEqual(got, group) {
		t.Errorf("after the refused updates = %+v, %v, want %+v", got, err, group)
	}
	if _, err := e.store.Update(e.admin, other.ID, ingressgatewaygroup.UpdateInput{IsDefault: &no}); err != nil {
		t.Errorf("unset the mark of a group that is not the default = %v", err)
	}
	missing := entity.NewID[ingressgatewaygroupid.Kind](uuid.Must(uuid.NewV7()))
	yes := true
	for _, in := range []ingressgatewaygroup.UpdateInput{{}, {Name: &name}, {IsDefault: &yes}} {
		if _, err := e.store.Update(e.admin, missing, in); !errors.Is(err, errcode.NotFound) {
			t.Errorf("Update of a missing group = %v, want NotFound", err)
		}
	}
}

func TestUpdateOfTheDefault(t *testing.T) {
	e := newEnv(t)
	in := input("old")
	in.IsDefault = true
	old := e.create(t, in)
	next := e.create(t, input("next"))

	yes := true
	got, err := e.store.Update(e.admin, next.ID, ingressgatewaygroup.UpdateInput{IsDefault: &yes})
	if err != nil || !got.IsDefault {
		t.Fatalf("Update = %+v, %v", got, err)
	}
	if want := []entity.RuntimeID{next.ID.Runtime(), old.ID.Runtime()}; !reflect.DeepEqual(e.audit.last, want) {
		t.Errorf("audit targets = %v, want %v", e.audit.last, want)
	}
	if _, err := e.store.Update(e.admin, next.ID, ingressgatewaygroup.UpdateInput{IsDefault: &yes}); err != nil {
		t.Fatal(err)
	}
	if want := []entity.RuntimeID{next.ID.Runtime()}; !reflect.DeepEqual(e.audit.last, want) {
		t.Errorf("audit targets of an update of the default = %v, want %v", e.audit.last, want)
	}

	groups := []ingressgatewaygroupid.IngressGatewayGroupID{old.ID, next.ID}
	for i := range 4 {
		groups = append(groups, e.create(t, input(fmt.Sprintf("group-%d", i))).ID)
	}
	errs := make([]error, 2*len(groups))
	var wg sync.WaitGroup
	for i, id := range groups {
		wg.Go(func() { _, errs[i] = e.store.Update(e.admin, id, ingressgatewaygroup.UpdateInput{IsDefault: &yes}) })
		wg.Go(func() {
			in := input(fmt.Sprintf("created-%d", i))
			in.IsDefault = true
			_, errs[len(groups)+i] = e.store.Create(e.admin, in)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if got := e.defaults(t); len(got) != 1 {
		t.Fatalf("defaults after concurrent writes = %v", got)
	}
}

func TestUpdateAndFrontends(t *testing.T) {
	e := newEnv(t)
	group := e.create(t, pooled("web"))
	other := e.create(t, pooled("other"))
	https := e.frontend(t, frontend{group: group.ID, port: 443, state: "applied"})
	failed := e.frontend(t, frontend{group: group.ID, port: 8443, state: "failed"})
	tcp := e.frontend(t, frontend{group: group.ID, port: 30000, state: "applied"})
	releasing := e.frontend(t, frontend{group: group.ID, port: 30001, state: "releasing"})
	moved := e.frontend(t, frontend{group: other.ID, port: 443, state: "applied", previous: &group.ID})
	elsewhere := e.frontend(t, frontend{group: other.ID, port: 443, state: "applied"})
	all := []uuid.UUID{https, failed, tcp, releasing, moved, elsewhere}
	name, network := "renamed", ingressgatewaygroup.NetworkInternal
	added := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.0.2.0/24")}

	for _, c := range []struct {
		step string
		in   ingressgatewaygroup.UpdateInput
		want []string
	}{
		{"name, network and the same values", ingressgatewaygroup.UpdateInput{Name: &name, Network: &network,
			WildcardDomain: patch.Set(*group.WildcardDomain), AllowedClientIPs: &group.AllowedClientIPs},
			[]string{"untouched", "untouched", "untouched", "untouched", "untouched", "untouched"}},
		{"a pool that keeps the used ports, without 443", ingressgatewaygroup.UpdateInput{HTTPSPorts: &[]int{8443, 9443}},
			[]string{"untouched", "untouched", "untouched", "untouched", "untouched", "untouched"}},
		{"allowed client IPs", ingressgatewaygroup.UpdateInput{AllowedClientIPs: &added},
			[]string{"untouched", "untouched", "pending", "untouched", "untouched", "untouched"}},
		{"the domain", ingressgatewaygroup.UpdateInput{WildcardDomain: patch.Set("new.example.com")},
			[]string{"pending", "pending", "pending", "untouched", "pending", "untouched"}},
		{"a cleared domain", ingressgatewaygroup.UpdateInput{WildcardDomain: patch.Null[string]()},
			[]string{"pending", "pending", "pending", "untouched", "pending", "untouched"}},
	} {
		e.reset(t)
		if _, err := e.store.Update(e.admin, group.ID, c.in); err != nil {
			t.Fatalf("%s: %v", c.step, err)
		}
		if got := e.states(t, all...); !slices.Equal(got, c.want) {
			t.Errorf("%s: frontends = %v, want %v", c.step, got, c.want)
		}
	}

	for _, c := range []struct {
		step string
		in   ingressgatewaygroup.UpdateInput
	}{
		{"remove a used HTTPS port", ingressgatewaygroup.UpdateInput{HTTPSPorts: &[]int{9443}}},
		{"remove the port of a releasing frontend", ingressgatewaygroup.UpdateInput{TCPPorts: &[]int{30000}}},
		{"move a used port to the other protocol", ingressgatewaygroup.UpdateInput{HTTPSPorts: &[]int{8443, 30000}, TCPPorts: &[]int{30001}}},
		{"empty the allowed client IPs with a TCP frontend", ingressgatewaygroup.UpdateInput{AllowedClientIPs: &[]netip.Prefix{}}},
	} {
		if _, err := e.store.Update(e.admin, group.ID, c.in); !errors.Is(err, errcode.Conflict) {
			t.Errorf("%s = %v, want Conflict", c.step, err)
		}
	}
}

func TestPurge(t *testing.T) {
	e := newEnv(t)
	in := input("default")
	in.IsDefault = true
	def := e.create(t, in)
	group := e.create(t, input("web"))
	d := seed.NewDomain(t, e.pool, seed.Domain{})
	project := seed.NewProject(t, e.pool, seed.Project{Domain: d})
	e.allow(t, allow{group: group.ID, holder: d.Runtime()})
	e.allow(t, allow{group: group.ID, holder: project.Runtime()})
	user := userCtx(seed.NewUser(t, e.pool, seed.User{Domain: d}), rbac.User)

	if _, err := e.store.Purge(user, group.ID); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a purge by a user = %v, want Forbidden", err)
	}
	missing := entity.NewID[ingressgatewaygroupid.Kind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.Purge(e.admin, missing); !errors.Is(err, errcode.NotFound) {
		t.Errorf("Purge of a missing group = %v, want NotFound", err)
	}
	if _, err := e.store.Purge(e.admin, def.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("Purge of a default group = %v, want Conflict", err)
	}

	releasing := e.frontend(t, frontend{group: group.ID, port: 443, state: "releasing"})
	if _, err := e.store.Purge(e.admin, group.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("Purge of a group with a releasing frontend = %v, want Conflict", err)
	}
	e.exec(t, `DELETE FROM ingress_frontends WHERE id = $1`, releasing)
	moved := e.frontend(t, frontend{group: def.ID, port: 443, state: "pending", previous: &group.ID})
	if _, err := e.store.Purge(e.admin, group.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("Purge of a group with the previous address of a frontend = %v, want Conflict", err)
	}
	e.exec(t, `DELETE FROM ingress_frontends WHERE id = $1`, moved)
	e.exec(t, `INSERT INTO execution_environments (name, kind) VALUES ('cluster-a', 'fake')`)
	e.exec(t, `INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind) SELECT $1, id, 'envoy' FROM execution_environments`, group.ID.UUID())
	if _, err := e.store.Purge(e.admin, group.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("Purge of a group with an ingress gateway = %v, want Conflict", err)
	}
	e.exec(t, `DELETE FROM ingress_gateways`)
	// The preset row names no runtime variant and no image.
	preset := uuid.Must(uuid.NewV7())
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO deployment_revision_presets (id, runtime_variant_id, name, rank, image_id, resource_opts, ingress_frontends_specified)
			VALUES ($1, gen_random_uuid(), 'p', 1, gen_random_uuid(), '{}', true)`, preset)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `INSERT INTO deployment_revision_preset_ingress_frontends (deployment_revision_preset_id, position, ingress_gateway_group_id)
		VALUES ($1, 1, $2)`, preset, group.ID.UUID())
	if _, err := e.store.Purge(e.admin, group.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("Purge of a group a preset lists = %v, want Conflict", err)
	}
	e.exec(t, `DELETE FROM deployment_revision_presets WHERE id = $1`, preset)

	// The graph rows that name the node of the group, on either side.
	graphRows := func() int {
		return e.count(t, fmt.Sprintf(`SELECT
    (SELECT count(*) FROM entity_memberships m JOIN virtual_entities v ON v.id IN (m.virtual_entity_id, m.member_entity_id) WHERE v.entity_id = '%[1]s')
  + (SELECT count(*) FROM scope_bindings b JOIN virtual_entities v ON v.id IN (b.virtual_entity_id, b.scope_entity_id) WHERE v.entity_id = '%[1]s')
  + (SELECT count(*) FROM virtual_entities WHERE entity_id = '%[1]s')
  + (SELECT count(*) FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = '%[1]s')`, group.ID.UUID()))
	}
	edges := func() int {
		return e.count(t, `SELECT (SELECT count(*) FROM entity_memberships) + (SELECT count(*) FROM scope_bindings)`)
	}
	rows, before := graphRows(), edges()
	got, err := e.store.Purge(e.admin, group.ID)
	if err != nil || !reflect.DeepEqual(got, group) {
		t.Fatalf("Purge = %+v, %v, want %+v", got, err, group)
	}
	if rows == 0 || graphRows() != 0 || edges() >= before {
		t.Errorf("graph rows of the group = %d then %d", rows, graphRows())
	}
	if _, err := e.store.Get(e.admin, group.ID); !errors.Is(err, errcode.NotFound) {
		t.Errorf("Get after Purge = %v, want NotFound", err)
	}
}

// waitForLock returns once a statement of the database waits for a lock.
func (e *env) waitForLock(t *testing.T) {
	t.Helper()
	e.exec(t, `DO $$ BEGIN
	FOR i IN 1..1000 LOOP
		EXIT WHEN EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock');
		PERFORM pg_sleep(0.01);
		PERFORM pg_stat_clear_snapshot();
	END LOOP;
	IF NOT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock') THEN
		RAISE EXCEPTION 'no statement waits for a lock';
	END IF;
END $$`)
}

// A purge waits for a frontend being added to the group, and then refuses.
func TestPurgeWhileAFrontendIsAdded(t *testing.T) {
	e := newEnv(t)
	group := e.create(t, input("web"))
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := insertFrontend(t.Context(), tx, frontend{group: group.ID, port: 443, state: "pending"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var purged error
	wg.Go(func() { _, purged = e.store.Purge(e.admin, group.ID) })
	e.waitForLock(t)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if !errors.Is(purged, errcode.Conflict) {
		t.Errorf("Purge = %v, want Conflict", purged)
	}
}

// An update and a purge of one group at the same time end as if one ran after the other.
func TestUpdateAndPurgeAtOnce(t *testing.T) {
	e := newEnv(t)
	yes := true
	for i := range 8 {
		group := e.create(t, input(fmt.Sprintf("web-%d", i)))
		var wg sync.WaitGroup
		var updated, purged error
		wg.Go(func() {
			_, updated = e.store.Update(e.admin, group.ID, ingressgatewaygroup.UpdateInput{IsDefault: &yes})
		})
		wg.Go(func() { _, purged = e.store.Purge(e.admin, group.ID) })
		wg.Wait()
		// The purge wins and the update finds no group, or the update wins and the group, now
		// the default, stays.
		purgeFirst := purged == nil && errors.Is(updated, errcode.NotFound)
		updateFirst := updated == nil && errors.Is(purged, errcode.Conflict)
		if !purgeFirst && !updateFirst {
			t.Fatalf("Update = %v, Purge = %v", updated, purged)
		}
	}
}

// A change of a frontend locks the groups it moves between FOR SHARE in the order of their ids.
// An update that moves the default mark between the same groups waits for it with no deadlock.
func TestDefaultMoveAndFrontendMoveAtOnce(t *testing.T) {
	yes := true
	for name, defaultFirst := range map[string]bool{"the default has the lower id": true, "the default has the higher id": false} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			low, high := input("low"), input("high")
			low.IsDefault, high.IsDefault = defaultFirst, !defaultFirst
			groups := []ingressgatewaygroupid.IngressGatewayGroupID{e.create(t, low).ID, e.create(t, high).ID}
			target := groups[0]
			if defaultFirst {
				target = groups[1]
			}
			tx, err := e.pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			// The store runs an update again after a deadlock, so this transaction finds one first.
			if _, err := tx.Exec(t.Context(), `SET LOCAL deadlock_timeout = '10ms'`); err != nil {
				t.Fatal(err)
			}
			const share = `SELECT FROM ingress_gateway_groups WHERE id = $1 FOR SHARE`
			if _, err := tx.Exec(t.Context(), share, groups[0]); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			var updated error
			wg.Go(func() { _, updated = e.store.Update(e.admin, target, ingressgatewaygroup.UpdateInput{IsDefault: &yes}) })
			e.waitForLock(t)
			_, locked := tx.Exec(t.Context(), share, groups[1])
			if err := errors.Join(locked, tx.Commit(t.Context())); err != nil {
				t.Errorf("the change of the frontend = %v", err)
			}
			wg.Wait()
			if updated != nil {
				t.Errorf("Update = %v", updated)
			}
		})
	}
}
