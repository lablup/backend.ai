package sessionstore_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// ingressGroup inserts an authenticated group of external clients that the domain and the
// project of the world allow, unless refused.
func (e *env) ingressGroup(t *testing.T, name string, allowed bool) ingressgatewaygroup.IngressGatewayGroupID {
	t.Helper()
	var id ingressgatewaygroup.IngressGatewayGroupID
	var global uuid.UUID
	e.Scan(t, &global, `SELECT id FROM global_entities WHERE name = 'global'`)
	err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(t.Context(), `INSERT INTO ingress_gateway_groups (name, purpose, network, https_ports, tcp_ports, allowed_client_ips)
			VALUES ($1, 'authenticated', 'external', '{443,8443,9443}', '{}', '{}') RETURNING id`, name).Scan(&id)
		if err != nil {
			return err
		}
		return graph.New().ProvisionIn(t.Context(), tx, id.Runtime(), []entity.RuntimeID{{Type: "global", UUID: global}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if allowed {
		e.Exec(t, `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
			VALUES (@g, 'domain', @d), (@g, 'project', @p)`, pgx.NamedArgs{"g": id, "d": e.Domain, "p": e.Project})
	}
	return id
}

// createWithFrontends makes a session of the image of the world with the apps ttyd, jupyter
// (HTTP), sshd (TCP) and the preopen port 8080.
func (e *env) createWithFrontends(t *testing.T, name string, items []session.AppFrontendInput) (session.Session, error) {
	t.Helper()
	e.imageLabels(t, `{"ai.backend.service-ports":"jupyter:http:8888,sshd:tcp:2222"}`, `{}`)
	image := entity.NewID[entity.ImageKind](e.Image)
	return e.store.Create(e.admin, session.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name,
		ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
		KernelGroup: session.KernelGroupInput{
			ImageID: &image, Resources: []session.SlotInput{slot("cpu", "1")}, PreopenPorts: []int32{8080},
		},
		IngressFrontends: items,
	})
}

func (e *env) number(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.Pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// written is every row a create leaves: the sessions, their apps, nodes and history and the
// ingresses.
func (e *env) written(t *testing.T) int {
	t.Helper()
	return e.number(t, `SELECT (SELECT count(*) FROM sessions) + (SELECT count(*) FROM session_apps)
		+ (SELECT count(*) FROM virtual_entities) + (SELECT count(*) FROM transition_history)
		+ (SELECT count(*) FROM ingresses) + (SELECT count(*) FROM ingress_backends)
		+ (SELECT count(*) FROM ingress_frontends)`)
}

// ingressRows are the ingresses of a session as `app group subdomain port state`.
func (e *env) ingressRows(t *testing.T, id entity.SessionID) []string {
	t.Helper()
	rows, err := e.Pool.Query(t.Context(), `SELECT b.app_name || ' ' || g.name || ' ' ||
			CASE WHEN f.subdomain = replace(f.id::text, '-', '') THEN '-' ELSE f.subdomain END || ' ' || f.port || ' ' || f.state
		FROM ingresses i
		JOIN ingress_backends b ON b.ingress_id = i.id
		JOIN ingress_frontends f ON f.ingress_id = i.id
		JOIN ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
		WHERE b.entity_id = $1 ORDER BY 1`, id.UUID())
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *env) keptGroups(t *testing.T, id entity.SessionID) []string {
	t.Helper()
	var out []string
	for _, a := range e.appsOf(t, id) {
		if a.GroupID != nil {
			out = append(out, a.Name+" "+a.GroupID.UUID().String())
		}
	}
	slices.Sort(out)
	return out
}

// A list left out, an empty list, a group alone and a name or a port are kept apart, and every
// item of an app with a name or a port is opened.
func TestCreateKeepsTheIngressFrontendsOfTheList(t *testing.T) {
	e := newEnv(t)
	inner, outer := e.ingressGroup(t, "inner", true), e.ingressGroup(t, "outer", true)
	third := e.ingressGroup(t, "third", true)
	item := func(app string, group ingressgatewaygroup.IngressGatewayGroupID, name string, port int) session.AppFrontendInput {
		out := session.AppFrontendInput{AppName: app, GroupID: group}
		if name != "" {
			out.Subdomain = &name
		}
		if port != 0 {
			out.Port = &port
		}
		return out
	}
	preferred := item("8080", third, "other", 8443)
	preferred.Enforcement = session.PortPreferred
	for _, c := range []struct {
		name    string
		items   []session.AppFrontendInput
		onStart bool
		kept    []string
		opened  []string
	}{
		{"left-out", nil, true, nil, nil},
		{"empty", []session.AppFrontendInput{}, false, nil, nil},
		{
			"groups",
			[]session.AppFrontendInput{item("jupyter", inner, "", 0), item("ttyd", outer, "", 0)},
			true, []string{"jupyter " + inner.UUID().String(), "ttyd " + outer.UUID().String()}, nil,
		},
		{
			"mixed",
			[]session.AppFrontendInput{item("jupyter", inner, "", 0), item("jupyter", outer, "", 8443), item("ttyd", inner, "", 0)},
			true, []string{"ttyd " + inner.UUID().String()},
			[]string{"jupyter inner - 443 pending", "jupyter outer - 8443 pending"},
		},
		{
			"named",
			[]session.AppFrontendInput{preferred, item("jupyter", third, "mine", 8443)},
			true, nil,
			// The strict item takes the port first, and the preferred one another of the pool.
			[]string{"8080 third other 9443 pending", "jupyter third mine 8443 pending"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := e.createWithFrontends(t, c.name, c.items)
			if err != nil {
				t.Fatal(err)
			}
			if got := e.number(t, `SELECT ingress_on_app_start::int FROM sessions WHERE id = $1`, out.ID.UUID()) == 1; got != c.onStart {
				t.Errorf("ingress_on_app_start = %t, want %t", got, c.onStart)
			}
			if got := e.keptGroups(t, out.ID); !slices.Equal(got, c.kept) {
				t.Errorf("kept groups = %v, want %v", got, c.kept)
			}
			if got := e.ingressRows(t, out.ID); !slices.Equal(got, c.opened) {
				t.Errorf("ingresses = %v, want %v", got, c.opened)
			}
		})
	}
}

// wantPath checks that err names the one field at path.
func wantPath(t *testing.T, err error, path string) {
	t.Helper()
	fields, ok := errors.AsType[entityext.FieldErrors](err)
	if !ok || len(fields) != 1 || fields[0].Path != path {
		t.Errorf("fields = %+v (%v), want the path %s", fields, err, path)
	}
}

// A refused list names the field and leaves nothing of the session.
func TestCreateRefusesAnIngressFrontendAndWritesNothing(t *testing.T) {
	e := newEnv(t)
	group, closed := e.ingressGroup(t, "open", true), e.ingressGroup(t, "closed", false)
	name, long, bad := "taken", strings.Repeat("a", 65), "Not A Name"
	port := func(p int) *int { return &p }
	first, err := e.createWithFrontends(t, "holder", []session.AppFrontendInput{{AppName: "jupyter", GroupID: group, Subdomain: &name, Port: port(443)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.createWithFrontends(t, "holder-port", []session.AppFrontendInput{{AppName: "jupyter", GroupID: group, Port: port(8443)}}); err != nil {
		t.Fatal(err)
	}
	kept := session.AppFrontendInput{AppName: "ttyd", GroupID: group}
	many := make([]session.AppFrontendInput, 101)
	for i := range many {
		many[i] = session.AppFrontendInput{AppName: "jupyter", GroupID: group, Port: port(i + 1)}
	}
	before := e.written(t)
	for _, c := range []struct {
		name  string
		items []session.AppFrontendInput
		kind  errcode.Kind
		path  string
	}{
		{"unknown app", []session.AppFrontendInput{{AppName: "none", GroupID: group}}, errcode.InvalidInput, "ingress_frontends[0].app_name"},
		{"TCP app", []session.AppFrontendInput{kept, {AppName: "sshd", GroupID: group}}, errcode.InvalidInput, "ingress_frontends[1].app_name"},
		{"group alone twice", []session.AppFrontendInput{kept, {AppName: "ttyd", GroupID: closed}}, errcode.InvalidInput, "ingress_frontends[1].app_name"},
		{"same group twice", []session.AppFrontendInput{{AppName: "ttyd", GroupID: group, Port: port(8443)}, kept}, errcode.InvalidInput, "ingress_frontends[1].ingress_gateway_group_id"},
		{"group not allowed", []session.AppFrontendInput{{AppName: "ttyd", GroupID: closed}}, errcode.InvalidInput, "ingress_frontends[0].ingress_gateway_group_id"},
		{"bad name", []session.AppFrontendInput{{AppName: "ttyd", GroupID: group, Subdomain: &bad}}, errcode.InvalidInput, "ingress_frontends[0]"},
		{"port outside the pool", []session.AppFrontendInput{{AppName: "ttyd", GroupID: group, Port: port(1)}}, errcode.InvalidInput, "ingress_frontends[0]"},
		{"too many", many, errcode.InvalidInput, "ingress_frontends"},
		{"name in use", []session.AppFrontendInput{{AppName: "ttyd", GroupID: group, Subdomain: &name}}, errcode.Conflict, "ingress_frontends[0].subdomain"},
		{"strict port in use", []session.AppFrontendInput{kept, {AppName: "jupyter", GroupID: group, Port: port(8443)}}, errcode.Conflict, "ingress_frontends[1].port"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.createWithFrontends(t, "refused", c.items)
			wantKind(t, err, c.kind)
			wantPath(t, err, c.path)
			if after := e.written(t); after != before {
				t.Errorf("rows = %d, want %d as before the create", after, before)
			}
		})
	}
	if got := e.ingressRows(t, first.ID); len(got) != 1 {
		t.Errorf("ingresses of the first session = %v, want one", got)
	}

	// An app name an image gives may be longer than the name of a backend.
	t.Run("app name too long", func(t *testing.T) {
		e.imageLabels(t, `{"ai.backend.service-ports":"`+long+`:http:8888"}`, `{}`)
		image, sessionName := entity.NewID[entity.ImageKind](e.Image), "long"
		_, err := e.store.Create(e.admin, session.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &sessionName,
			ResourceGroupID:  ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
			KernelGroup:      session.KernelGroupInput{ImageID: &image, Resources: []session.SlotInput{slot("cpu", "1")}},
			IngressFrontends: []session.AppFrontendInput{{AppName: long, GroupID: group, Port: port(9443)}},
		})
		wantKind(t, err, errcode.InvalidInput)
		wantPath(t, err, "ingress_frontends[0]")
		if after := e.written(t); after != before {
			t.Errorf("rows = %d, want %d as before the create", after, before)
		}
	})
}

// A preferred port with no free port in the pool is refused.
func TestCreateRefusesAPreferredPortWithAFullPool(t *testing.T) {
	e := newEnv(t)
	group := e.ingressGroup(t, "full", true)
	e.Exec(t, `UPDATE ingress_gateway_groups SET https_ports = '{443,8443}' WHERE id = @id`, pgx.NamedArgs{"id": group})
	items := []session.AppFrontendInput{{AppName: "jupyter", GroupID: group, Port: ptr(8443), Enforcement: session.PortPreferred}}
	if _, err := e.createWithFrontends(t, "first", items); err != nil {
		t.Fatal(err)
	}
	before := e.written(t)
	_, err := e.createWithFrontends(t, "second", items)
	wantKind(t, err, errcode.Conflict)
	wantPath(t, err, "ingress_frontends[0]")
	if after := e.written(t); after != before {
		t.Errorf("rows = %d, want %d as before the create", after, before)
	}
}

// Of two creates that ask for the same name at once, one makes a session.
func TestCreatesAtOnceWithTheSameNameMakeOneSession(t *testing.T) {
	e := newEnv(t)
	group := e.ingressGroup(t, "once", true)
	e.imageLabels(t, `{"ai.backend.service-ports":"jupyter:http:8888"}`, `{}`)
	image, subdomain := entity.NewID[entity.ImageKind](e.Image), "one"
	errs := make(chan error, 2)
	for _, name := range []string{"left", "right"} {
		go func() {
			_, err := e.store.Create(e.admin, session.CreateInput{
				ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name,
				ResourceGroupID:  ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
				KernelGroup:      session.KernelGroupInput{ImageID: &image, Resources: []session.SlotInput{slot("cpu", "1")}},
				IngressFrontends: []session.AppFrontendInput{{AppName: "jupyter", GroupID: group, Subdomain: &subdomain}},
			})
			errs <- err
		}()
	}
	failed := 0
	for range 2 {
		if err := <-errs; err != nil {
			failed++
			wantKind(t, err, errcode.Conflict)
		}
	}
	if n := e.number(t, `SELECT count(*) FROM sessions`); failed != 1 || n != 1 {
		t.Errorf("failed = %d, sessions = %d, want 1 and 1", failed, n)
	}
}

// A create that meets the purge of a group it names waits for it and then fails without a
// deadlock, whether it keeps the group or opens an ingress in it.
func TestCreateWaitsForThePurgeOfItsGroup(t *testing.T) {
	for _, c := range []struct {
		name string
		port *int
	}{{"kept", nil}, {"opened", ptr(443)}} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			group := e.ingressGroup(t, "gone", true)
			e.imageLabels(t, `{"ai.backend.service-ports":"jupyter:http:8888"}`, `{}`)
			purge, err := e.Pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = purge.Rollback(t.Context()) }()
			if _, err := purge.Exec(t.Context(), `SELECT id FROM ingress_gateway_groups WHERE id = $1 FOR UPDATE`, group); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := e.createWithFrontends(t, "waits", []session.AppFrontendInput{{AppName: "jupyter", GroupID: group, Port: c.port}})
				done <- err
			}()
			require.Eventually(t, func() bool {
				return e.number(t, `SELECT count(*) FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
			}, 10*time.Second, 10*time.Millisecond)
			if _, err := purge.Exec(t.Context(), `DELETE FROM ingress_gateway_groups WHERE id = $1`, group); err != nil {
				t.Fatal(err)
			}
			if err := purge.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			err = <-done
			wantKind(t, err, errcode.InvalidInput)
			wantPath(t, err, "ingress_frontends[0].ingress_gateway_group_id")
			if n := e.number(t, `SELECT count(*) FROM sessions`); n != 0 {
				t.Errorf("sessions = %d, want none", n)
			}
		})
	}
}

// A create that meets the unlink of a group it names waits for it and is refused, and one that
// has checked the group makes the unlink wait.
func TestCreateAndUnlinkOfItsGroupWaitForEachOther(t *testing.T) {
	for _, c := range []struct {
		name string
		port *int
	}{{"kept", nil}, {"opened", ptr(443)}} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			group := e.ingressGroup(t, "unlinked", true)
			e.imageLabels(t, `{"ai.backend.service-ports":"jupyter:http:8888"}`, `{}`)
			items := []session.AppFrontendInput{{AppName: "jupyter", GroupID: group, Port: c.port}}
			// hold begins a transaction that runs sql and then a create until it waits for a lock.
			hold := func(name, sql string, id any) (pgx.Tx, <-chan error) {
				tx, err := e.Pool.Begin(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
				if _, err := tx.Exec(t.Context(), sql, id); err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() {
					_, err := e.createWithFrontends(t, name, items)
					done <- err
				}()
				require.Eventually(t, func() bool {
					return e.number(t, `SELECT count(*) FROM pg_stat_activity
						WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
				}, 10*time.Second, 10*time.Millisecond)
				return tx, done
			}
			const unlockedGroup = `SELECT FROM ingress_gateway_groups WHERE id = $1 FOR NO KEY UPDATE`

			// The create holds the group while it waits for the resource group, which its
			// session refers to.
			tx, done := hold("first", `SELECT FROM resource_groups WHERE id = $1 FOR UPDATE`, e.Group)
			_, err := e.Pool.Exec(t.Context(), unlockedGroup+` NOWAIT`, group)
			if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "55P03" {
				t.Errorf("the lock of the group by an unlink = %v, want not available", err)
			}
			if err := tx.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}

			unlink, done := hold("second", unlockedGroup, group)
			if _, err := unlink.Exec(t.Context(), `DELETE FROM entity_ingress_gateway_group_relations
				WHERE ingress_gateway_group_id = $1 AND entity_type = 'project'`, group); err != nil {
				t.Fatal(err)
			}
			if err := unlink.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			err = <-done
			wantKind(t, err, errcode.InvalidInput)
			wantPath(t, err, "ingress_frontends[0].ingress_gateway_group_id")
			if n := e.number(t, `SELECT count(*) FROM sessions`); n != 1 {
				t.Errorf("sessions = %d, want the first one alone", n)
			}
		})
	}
}

// A purge of a kept group leaves the app with no group.
func TestPurgeOfAKeptGroupClearsTheApp(t *testing.T) {
	e := newEnv(t)
	group := e.ingressGroup(t, "kept", true)
	out, err := e.createWithFrontends(t, "kept", []session.AppFrontendInput{{AppName: "jupyter", GroupID: group}})
	if err != nil {
		t.Fatal(err)
	}
	e.Exec(t, `DELETE FROM ingress_gateway_groups WHERE id = @id`, pgx.NamedArgs{"id": group})
	if got := e.keptGroups(t, out.ID); len(got) != 0 {
		t.Errorf("kept groups = %v, want none", got)
	}
}
