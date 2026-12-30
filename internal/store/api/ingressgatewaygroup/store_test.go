package ingressgatewaygroupstore_test

import (
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
)

func TestCreateAndGet(t *testing.T) {
	e := newEnv(t)
	domain := "apps.example.com"
	in := input("web")
	in.Purpose, in.Network, in.WildcardDomain = ingressgatewaygroup.PurposePublic, ingressgatewaygroup.NetworkInternal, &domain
	in.Ports = ingressgatewaygroup.PortPool{HTTPS: []int{443, 8443}, TCP: []int{30000}}
	in.AllowedClientIPs = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("2001:db8::/32")}

	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := ingressgatewaygroup.IngressGatewayGroup{
		ID: created.ID, Name: "web", Purpose: in.Purpose, Network: in.Network, WildcardDomain: &domain,
		Ports: in.Ports, AllowedClientIPs: in.AllowedClientIPs, CreatedAt: created.CreatedAt, UpdatedAt: created.UpdatedAt,
	}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(created, want) {
		t.Fatalf("created = %+v, got = %+v, want %+v", created, got, want)
	}

	empty, err := e.store.Create(e.admin, input("empty"))
	if err != nil {
		t.Fatal(err)
	}
	if empty.WildcardDomain != nil || len(empty.Ports.HTTPS)+len(empty.Ports.TCP)+len(empty.AllowedClientIPs) != 0 || empty.IsDefault {
		t.Fatalf("a group with no optional value = %+v", empty)
	}
	missing := entity.NewID[ingressgatewaygroupid.Kind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.Get(e.admin, missing); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get of a missing group = %v, want NotFound", err)
	}
}

func TestCreateRefused(t *testing.T) {
	e := newEnv(t)
	domain := "apps.example.com"
	in := input("first")
	in.WildcardDomain = &domain
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
	in.Name = "second"
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a taken wildcard domain = %v, want Conflict", err)
	}
	if _, err := e.store.Create(e.admin, input("first")); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a taken name = %v, want Conflict", err)
	}
	bad := input("bad")
	bad.Ports.TCP = []int{443}
	if _, err := e.store.Create(e.admin, bad); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("443 as a TCP port = %v, want InvalidInput", err)
	}
	d := seed.NewDomain(t, e.pool, seed.Domain{})
	user := userCtx(seed.NewUser(t, e.pool, seed.User{Domain: d}), rbac.User)
	if _, err := e.store.Create(user, input("user")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a create by a user = %v, want Forbidden", err)
	}
}

func TestReadByTheUsersAllowedToUseTheGroup(t *testing.T) {
	e := newEnv(t)
	group, err := e.store.Create(e.admin, input("shared"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.store.Create(e.admin, input("other"))
	if err != nil {
		t.Fatal(err)
	}
	d := seed.NewDomain(t, e.pool, seed.Domain{})
	allowedDomain := seed.NewDomain(t, e.pool, seed.Domain{})
	project := seed.NewProject(t, e.pool, seed.Project{Domain: d})
	stranger := seed.NewProject(t, e.pool, seed.Project{Domain: d})
	member := seed.NewUser(t, e.pool, seed.User{Domain: d})
	outsider := seed.NewUser(t, e.pool, seed.User{Domain: d})
	domainUser := seed.NewUser(t, e.pool, seed.User{Domain: allowedDomain})
	// The presets of the domains and the projects give their users the READ of an ingress gateway group;
	// the test database has no preset, so each scope gets the same grant as a role.
	for _, scope := range []entity.RuntimeID{project.Runtime(), stranger.Runtime()} {
		seed.NewRole(t, e.pool, seed.Role{Scope: scope, Grants: readGroup(), AutoAssign: true})
	}
	seed.NewRole(t, e.pool, seed.Role{Scope: allowedDomain.Runtime(), Grants: readGroup(), Users: []entity.UserID{domainUser}})
	seed.Join(t, e.pool, seed.Membership{Project: project, User: member})
	seed.Join(t, e.pool, seed.Membership{Project: stranger, User: outsider})
	e.allow(t, allow{group: group.ID, holder: project.Runtime()})
	e.allow(t, allow{group: group.ID, holder: allowedDomain.Runtime()})

	for _, user := range []struct {
		name    string
		id      entity.UserID
		allowed bool
	}{
		{"a member of an allowed project", member, true},
		{"a user of an allowed domain", domainUser, true},
		{"a member of another project", outsider, false},
	} {
		ctx := userCtx(user.id, rbac.User)
		_, err := e.store.Get(ctx, group.ID)
		if user.allowed != (err == nil) || (!user.allowed && !errors.Is(err, errcode.Forbidden)) {
			t.Errorf("Get by %s = %v, allowed %v", user.name, err, user.allowed)
		}
		if _, err := e.store.Get(ctx, other.ID); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("Get of a group not allowed by %s = %v, want Forbidden", user.name, err)
		}
		res, err := e.store.BulkGet(ctx, []ingressgatewaygroupid.IngressGatewayGroupID{group.ID, other.ID})
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if user.allowed {
			want = 1
		}
		if len(res.Successes) != want || len(res.Failed) != 2-want {
			t.Errorf("BulkGet by %s = %+v, want %d read", user.name, res, want)
		}
	}
	res, err := e.store.BulkGet(e.admin, []ingressgatewaygroupid.IngressGatewayGroupID{group.ID, other.ID})
	if err != nil || len(res.Successes) != 2 {
		t.Fatalf("BulkGet by a superadmin = %+v, %v", res, err)
	}
}

func TestAUserOfACreatedDomainReadsTheDefaultAuthenticatedGroup(t *testing.T) {
	e := newEnv(t)
	d := domainstoretest.New(t, e.pool).Create(t, "team")
	user := seed.NewUser(t, e.pool, seed.User{Domain: d.ID})
	seed.NewRole(t, e.pool, seed.Role{Scope: d.ID.Runtime(), Grants: readGroup(), Users: []entity.UserID{user}})
	ids := map[string]ingressgatewaygroupid.IngressGatewayGroupID{}
	for _, name := range []string{"default-authenticated", "default-public"} {
		var id ingressgatewaygroupid.IngressGatewayGroupID
		if err := e.pool.QueryRow(t.Context(), `SELECT id FROM ingress_gateway_groups WHERE name = $1`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	ctx := userCtx(user, rbac.User)
	if _, err := e.store.Get(ctx, ids["default-authenticated"]); err != nil {
		t.Errorf("Get of the default authenticated group = %v", err)
	}
	if _, err := e.store.Get(ctx, ids["default-public"]); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("Get of the default public group = %v, want Forbidden", err)
	}
}

func readGroup() []seed.Grant {
	return []seed.Grant{{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead}}
}

func TestOneDefaultOfAPurpose(t *testing.T) {
	e := newEnv(t)
	in := input("new-default")
	in.IsDefault = true
	created, err := e.store.Create(e.admin, in)
	if err != nil || !created.IsDefault {
		t.Fatalf("Create = %+v, %v", created, err)
	}
	if got := e.defaults(t); !reflect.DeepEqual(got, []string{"new-default"}) {
		t.Fatalf("defaults = %v", got)
	}
	if n := e.count(t, `SELECT count(*) FROM ingress_gateway_groups WHERE is_default AND purpose = 'public'`); n != 1 {
		t.Fatalf("defaults of the other purpose = %d", n)
	}

	const creates = 8
	errs := make([]error, creates)
	var wg sync.WaitGroup
	for i := range creates {
		wg.Go(func() {
			in := input(fmt.Sprintf("concurrent-%d", i))
			in.IsDefault = true
			_, errs[i] = e.store.Create(e.admin, in)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if got := e.defaults(t); len(got) != 1 {
		t.Fatalf("defaults after concurrent creates = %v", got)
	}
}

func TestAuditNamesTheGroupThatLostTheDefault(t *testing.T) {
	e := newEnv(t)
	in := input("old")
	in.IsDefault = true
	old, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Name = "new"
	next, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if want := []entity.RuntimeID{next.ID.Runtime(), old.ID.Runtime()}; !reflect.DeepEqual(e.audit.last, want) {
		t.Errorf("audit targets = %v, want %v", e.audit.last, want)
	}
}

// A create that ends in a deadlock runs again. When the default changed between the runs, its
// audit entry names the group that lost the mark in the last run only.
func TestAuditTargetsOfACreateRunAgain(t *testing.T) {
	e := newEnv(t)
	other, err := e.store.Create(e.admin, input("other"))
	if err != nil {
		t.Fatal(err)
	}
	in := input("old")
	in.IsDefault = true
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
	// The first run fails once move waits for the lock it holds, so move is next. A sequence
	// keeps its value over a rollback.
	_, err = e.pool.Exec(t.Context(), `CREATE SEQUENCE runs;
CREATE FUNCTION deadlock_once() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
	IF nextval('runs') = 1 THEN
		FOR i IN 1..1000 LOOP
			EXIT WHEN EXISTS (SELECT FROM pg_locks l JOIN pg_database d ON d.oid = l.database WHERE l.locktype = 'advisory' AND NOT l.granted AND d.datname = current_database());
			PERFORM pg_sleep(0.01);
		END LOOP;
		RAISE EXCEPTION USING ERRCODE = 'deadlock_detected';
	END IF;
	RETURN NEW;
END $$;
CREATE TRIGGER deadlock_once BEFORE INSERT ON ingress_gateway_groups FOR EACH ROW EXECUTE FUNCTION deadlock_once()`)
	if err != nil {
		t.Fatal(err)
	}
	const move = `DO $$ BEGIN
	FOR i IN 1..1000 LOOP
		EXIT WHEN (SELECT is_called FROM runs);
		PERFORM pg_sleep(0.01);
	END LOOP;
	IF NOT (SELECT is_called FROM runs) THEN
		RAISE EXCEPTION 'the create did not reach the insert';
	END IF;
	PERFORM pg_advisory_xact_lock(hashtextextended('ingress_gateway_group_default:authenticated', 0));
	UPDATE ingress_gateway_groups SET is_default = false WHERE name = 'old';
	UPDATE ingress_gateway_groups SET is_default = true WHERE name = 'other';
END $$`
	var wg sync.WaitGroup
	var moved error
	wg.Go(func() { _, moved = e.pool.Exec(t.Context(), move) })
	in.Name = "new"
	next, err := e.store.Create(e.admin, in)
	wg.Wait()
	if err := errors.Join(err, moved); err != nil {
		t.Fatal(err)
	}
	if want := []entity.RuntimeID{next.ID.Runtime(), other.ID.Runtime()}; !reflect.DeepEqual(e.audit.last, want) {
		t.Errorf("audit targets = %v, want %v", e.audit.last, want)
	}
}

func TestFailedCreateLeavesNothing(t *testing.T) {
	e := newEnv(t)
	before := e.defaults(t)
	nodes := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_type = 'ingress_gateway_group'`)
	// The write of the node fails after the default mark moved and the row was inserted.
	_, err := e.pool.Exec(t.Context(), `CREATE FUNCTION fail_node() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no node'; END $$;
CREATE TRIGGER fail_node BEFORE INSERT ON virtual_entities FOR EACH ROW WHEN (NEW.entity_type = 'ingress_gateway_group') EXECUTE FUNCTION fail_node()`)
	if err != nil {
		t.Fatal(err)
	}
	in := input("broken")
	in.IsDefault = true
	if _, err := e.store.Create(e.admin, in); err == nil {
		t.Fatal("the create did not fail")
	}
	if got := e.defaults(t); !reflect.DeepEqual(got, before) {
		t.Errorf("defaults = %v, want %v", got, before)
	}
	if n := e.count(t, `SELECT count(*) FROM ingress_gateway_groups WHERE name = 'broken'`); n != 0 {
		t.Errorf("rows of the failed create = %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_type = 'ingress_gateway_group'`); n != nodes {
		t.Errorf("nodes = %d, want %d", n, nodes)
	}
}
