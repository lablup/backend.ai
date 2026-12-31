package ingressfrontendstore

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
)

// appSessions is env with the group public and private allowed, private the default
// authenticated group, and sessions with the apps jupyter and terminal (HTTP) and sshd (TCP).
type appSessions struct {
	*env
	resourceGroup entity.ResourceGroupID
}

func newAppSessions(t *testing.T) appSessions {
	t.Helper()
	e := newEnv(t)
	group := e.sessionWritable()
	e.exec(`UPDATE ingress_gateway_groups SET is_default = false WHERE purpose = 'authenticated'`, pgx.NamedArgs{})
	e.exec(`UPDATE ingress_gateway_groups SET is_default = true WHERE id = @id`, pgx.NamedArgs{"id": e.private.UUID()})
	e.exec(`UPDATE ingress_gateway_groups SET https_ports = '{8444,8445}' WHERE id IN (@public, @private)`,
		pgx.NamedArgs{"public": e.public.UUID(), "private": e.private.UUID()})
	return appSessions{env: e, resourceGroup: group}
}

func (e appSessions) session() entity.SessionID {
	id := e.f.Session(sessionstoretest.SessionSpec{Project: e.project, User: e.userID, Group: e.resourceGroup})
	e.exec(`INSERT INTO session_apps (session_id, name, protocol, port)
		VALUES (@id, 'jupyter', 'http', 8888), (@id, 'terminal', 'http', 7681), (@id, 'sshd', 'tcp', 22)`, pgx.NamedArgs{"id": id.UUID()})
	return id
}

func (e appSessions) save(session entity.SessionID, group ingressgatewaygroup.IngressGatewayGroupID) {
	e.exec(`UPDATE session_apps SET ingress_gateway_group_id = @group WHERE session_id = @id AND name = 'jupyter'`,
		pgx.NamedArgs{"group": group.UUID(), "id": session.UUID()})
}

func (e appSessions) create(session entity.SessionID, app string, frontends ...ingressfrontend.CreateInput) (ingressfrontend.Ingress, error) {
	return e.store.CreateSessionIngress(e.admin, ingressfrontend.CreateSessionIngressInput{SessionID: session, AppName: app, Frontends: frontends})
}

func (e appSessions) rows(session entity.SessionID) int {
	var n int
	if err := e.pool.QueryRow(e.f.T.Context(), `SELECT count(*) FROM ingresses WHERE entity_id = $1`, session.UUID()).Scan(&n); err != nil {
		e.f.T.Fatal(err)
	}
	return n
}

// refusal is a refused create of an ingress of session: path is the field it names, "" for none,
// and had the ingresses the session has.
type refusal struct {
	name    string
	session entity.SessionID
	err     error
	kind    errcode.Kind
	path    string
	had     int
}

// refused checks the error of a refusal and that it left no ingress behind.
func (e appSessions) refused(r refusal) {
	e.f.T.Helper()
	name, session, err, path, had := r.name, r.session, r.err, r.path, r.had
	if !errors.Is(err, r.kind) {
		e.f.T.Errorf("%s = %v, want %v", name, err, r.kind)
		return
	}
	var fields entityext.FieldErrors
	errors.As(err, &fields)
	got := make([]string, len(fields))
	for i, f := range fields {
		got[i] = f.Path
	}
	if path == "" && len(got) != 0 || path != "" && !slices.Contains(got, path) {
		e.f.T.Errorf("%s names %q, want %q (%v)", name, got, path, err)
	}
	if n := e.rows(session); n != had {
		e.f.T.Errorf("%s left %d ingresses, want %d", name, n, had)
	}
}

// addresslessIngress gives the session an ingress of the app with no frontend.
func (e appSessions) addresslessIngress(session entity.SessionID, app string) {
	backend := entity.NewFieldID[ingressfrontendid.BackendKind](uuid.Must(uuid.NewV7()))
	e.exec(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', @session) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (id, entity_type, entity_id, app_name, ingress_id)
		SELECT @id::uuid, entity_type, entity_id, @app::varchar, id FROM i`,
		pgx.NamedArgs{"id": backend.UUID(), "session": session.UUID(), "app": app})
	e.ingressNode(backend)
}

// scopes lists the projects and the users whose scope the ingress is in, as type:id.
func (e appSessions) scopes(id ingress.IngressID) []string {
	rows, err := e.pool.Query(e.f.T.Context(), `SELECT h.entity_type || ':' || h.entity_id::text
		FROM virtual_entities n
		JOIN entity_memberships m ON m.member_entity_id = n.id
		JOIN virtual_entities h ON h.id = m.virtual_entity_id
		WHERE n.entity_type = 'ingress' AND n.entity_id = $1 AND h.entity_type IN ('project', 'user') ORDER BY 1`, id.UUID())
	if err != nil {
		e.f.T.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.f.T.Fatal(err)
	}
	return out
}

// The group of an ingress with no list is the saved one, or the default authenticated one; a
// list is made as given. A session created with an empty list takes it too.
func TestCreateSessionIngress(t *testing.T) {
	t.Parallel()
	e := newAppSessions(t)
	cases := []struct {
		name      string
		saved     *ingressgatewaygroup.IngressGatewayGroupID
		noOnStart bool
		// otherUser makes the session one of a user other than the caller.
		otherUser bool
		frontends []ingressfrontend.CreateInput
		want      []ingressgatewaygroup.IngressGatewayGroupID
	}{
		{name: "saved", saved: &e.public, want: []ingressgatewaygroup.IngressGatewayGroupID{e.public}},
		{name: "default", want: []ingressgatewaygroup.IngressGatewayGroupID{e.private}},
		{name: "empty list at the create of the session", noOnStart: true, want: []ingressgatewaygroup.IngressGatewayGroupID{e.private}},
		{name: "session of another user", otherUser: true, want: []ingressgatewaygroup.IngressGatewayGroupID{e.private}},
		{
			name: "list", saved: &e.public,
			frontends: []ingressfrontend.CreateInput{{GroupID: e.public, Subdomain: new("nb"), Port: new(8444)}, {GroupID: e.private}},
			want:      []ingressgatewaygroup.IngressGatewayGroupID{e.public, e.private},
		},
	}
	for _, c := range cases {
		session, owner := e.session(), e.userID
		if c.otherUser {
			owner = e.f.User(e.f.Domain())
			e.exec(`UPDATE sessions SET user_id = @user WHERE id = @id`, pgx.NamedArgs{"user": owner.UUID(), "id": session.UUID()})
		}
		if c.saved != nil {
			e.save(session, *c.saved)
		}
		if c.noOnStart {
			e.exec(`UPDATE sessions SET ingress_on_app_start = false WHERE id = @id`, pgx.NamedArgs{"id": session.UUID()})
		}
		e.woken = nil
		got, err := e.create(session, "jupyter", c.frontends...)
		if err != nil {
			t.Fatalf("%s: CreateSessionIngress = %v", c.name, err)
		}
		if got.Target != session.Runtime() || got.AppName == nil || *got.AppName != "jupyter" || got.TargetPort != nil || len(got.Frontends) != len(c.want) {
			t.Fatalf("%s: CreateSessionIngress = %+v; want the ingress of the app with %d frontends", c.name, got, len(c.want))
		}
		scopes := []string{"project:" + e.project.UUID().String(), "user:" + owner.UUID().String()}
		if in := e.scopes(got.ID); !slices.Equal(in, scopes) {
			t.Errorf("%s: the ingress is in %v, want the project and the user of the session %v", c.name, in, scopes)
		}
		for _, f := range got.Frontends {
			if !slices.Contains(c.want, f.Group.ID) || f.State != ingressfrontend.StatePending || f.URL != nil {
				t.Errorf("%s: frontend = %+v; want a pending one in %v", c.name, f, c.want)
			}
			if c.name == "list" && f.Group.ID == e.public && (f.Subdomain != "nb" || f.Port != 8444) {
				t.Errorf("%s: frontend = %+v; want the name and port given", c.name, f)
			}
		}
		if !slices.Equal(e.woken, wakeups{entity.SessionKind{}.Type()}) {
			t.Errorf("%s woke %v, want the session worker once", c.name, e.woken)
		}
		var onStart bool
		if err := e.pool.QueryRow(t.Context(), `SELECT ingress_on_app_start FROM sessions WHERE id = $1`, session.UUID()).Scan(&onStart); err != nil || onStart == c.noOnStart {
			t.Errorf("%s: ingress_on_app_start = %v, %v; want it kept", c.name, onStart, err)
		}
	}
}

func TestCreateSessionIngressRefusesTheInput(t *testing.T) {
	t.Parallel()
	e := newAppSessions(t)
	session := e.session()
	long := strings.Repeat("a", 65)
	e.exec(`INSERT INTO session_apps (session_id, name, protocol, port) VALUES (@id, @name, 'http', 9000)`,
		pgx.NamedArgs{"id": session.UUID(), "name": long})
	unlinked := e.group("unlinked", "authenticated", "internal")
	one := func(f ingressfrontend.CreateInput) []ingressfrontend.CreateInput {
		return []ingressfrontend.CreateInput{f}
	}
	cases := []struct {
		name, app, path string
		frontends       []ingressfrontend.CreateInput
	}{
		{name: "empty list", app: "jupyter", path: "frontends", frontends: []ingressfrontend.CreateInput{}},
		{name: "too many", app: "jupyter", path: "frontends", frontends: make([]ingressfrontend.CreateInput, 101)},
		{name: "group twice", app: "jupyter", path: "frontends[1].ingress_gateway_group_id",
			frontends: []ingressfrontend.CreateInput{{GroupID: e.public}, {GroupID: e.public}}},
		{name: "no such app", app: "vscode", path: "app_name"},
		{name: "TCP app", app: "sshd", path: "app_name"},
		{name: "long name", app: long, path: "app_name"},
		{name: "long name with a list", app: long, path: "app_name", frontends: one(ingressfrontend.CreateInput{GroupID: e.public})},
		{name: "group not allowed", app: "jupyter", path: "frontends[0]", frontends: one(ingressfrontend.CreateInput{GroupID: unlinked})},
		{name: "port not in the pool", app: "jupyter", path: "frontends[0]",
			frontends: one(ingressfrontend.CreateInput{GroupID: e.public, Port: new(12345)})},
	}
	for _, c := range cases {
		e.woken = nil
		_, err := e.store.CreateSessionIngress(e.admin, ingressfrontend.CreateSessionIngressInput{SessionID: session, AppName: c.app, Frontends: c.frontends})
		e.refused(refusal{name: c.name, session: session, err: err, kind: errcode.InvalidInput, path: c.path})
		if len(e.woken) != 0 {
			t.Errorf("%s woke %v", c.name, e.woken)
		}
	}

	e.save(session, unlinked)
	_, err := e.create(session, "jupyter")
	e.refused(refusal{name: "saved group not allowed", session: session, err: err, kind: errcode.InvalidInput, path: "app_name"})
	e.exec(`UPDATE ingress_gateway_groups SET is_default = false`, pgx.NamedArgs{})
	_, err = e.create(session, "terminal")
	e.refused(refusal{name: "no default group", session: session, err: err, kind: errcode.InvalidInput, path: "app_name"})

	replica := e.session()
	e.makeReplica(replica)
	_, err = e.create(replica, "jupyter")
	e.refused(refusal{name: "replica", session: replica, err: err, kind: errcode.InvalidInput})
}

// The state of a session decides the create.
func TestCreateSessionIngressByTheStateOfTheSession(t *testing.T) {
	t.Parallel()
	e := newAppSessions(t)
	cases := []struct {
		name, state, desired string
		want                 error
	}{
		{name: "stop requested", state: "running", desired: "stopped"},
		{name: "stopped", state: "stopped", desired: "stopped"},
		// The sessions of the test have no kernel: the address waits for the main one.
		{name: "no main kernel yet", state: "pending", desired: "running"},
		{name: "termination requested", state: "running", desired: "terminated", want: errcode.Conflict},
		{name: "terminating", state: "terminating", desired: "terminated", want: errcode.Conflict},
		{name: "terminated", state: "terminated", desired: "terminated", want: errcode.Conflict},
		{name: "cancelled", state: "cancelled", desired: "running", want: errcode.Conflict},
	}
	for _, c := range cases {
		session := e.session()
		e.exec(`UPDATE sessions SET state = @state::varchar, desired_state = @desired,
			terminated_at = CASE WHEN @state::varchar IN ('terminated', 'cancelled') THEN now() END WHERE id = @id`,
			pgx.NamedArgs{"id": session.UUID(), "state": c.state, "desired": c.desired})
		got, err := e.create(session, "jupyter")
		if c.want == nil {
			if err != nil || len(got.Frontends) != 1 || got.Frontends[0].State != ingressfrontend.StatePending {
				t.Errorf("%s: CreateSessionIngress = %+v, %v; want a pending address", c.name, got, err)
			}
			var kernels int
			if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM kernels WHERE session_id = $1`, session.UUID()).Scan(&kernels); err != nil || kernels != 0 {
				t.Errorf("%s: the session has %d kernels, %v; want none", c.name, kernels, err)
			}
			continue
		}
		e.refused(refusal{name: c.name, session: session, err: err, kind: errcode.Conflict})
	}
}

func TestCreateSessionIngressRefusesTheConflicts(t *testing.T) {
	t.Parallel()
	e := newAppSessions(t)
	session := e.session()
	if _, err := e.create(session, "jupyter", ingressfrontend.CreateInput{GroupID: e.public, Subdomain: new("nb"), Port: new(8444)}); err != nil {
		t.Fatal(err)
	}
	_, err := e.create(session, "jupyter", ingressfrontend.CreateInput{GroupID: e.private})
	e.refused(refusal{name: "app with an ingress", session: session, err: err, kind: errcode.Conflict, path: "app_name", had: 1})
	_, err = e.create(session, "terminal", ingressfrontend.CreateInput{GroupID: e.public, Subdomain: new("nb")})
	e.refused(refusal{name: "name in use", session: session, err: err, kind: errcode.Conflict, path: "frontends[0].subdomain", had: 1})
	_, err = e.create(session, "terminal", ingressfrontend.CreateInput{GroupID: e.public, Port: new(8444)})
	e.refused(refusal{name: "port in use", session: session, err: err, kind: errcode.Conflict, path: "frontends[0].port", had: 1})

	bare := e.session()
	e.addresslessIngress(bare, "jupyter")
	_, err = e.create(bare, "jupyter")
	e.refused(refusal{name: "app with an ingress with no frontend", session: bare, err: err, kind: errcode.Conflict, path: "app_name", had: 1})
	e.exec(`UPDATE ingresses SET desired_state = 'purged' WHERE entity_id = @id`, pgx.NamedArgs{"id": bare.UUID()})
	_, err = e.create(bare, "jupyter")
	e.refused(refusal{name: "app with an ingress being deleted", session: bare, err: err, kind: errcode.Conflict, path: "app_name", had: 1})
	err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		app, found, err := e.store.claim.SessionApp(t.Context(), tx, bare, "jupyter")
		if err == nil && (!found || app.Ingress == uuid.Nil || !app.Purging || app.SavedGroup != uuid.Nil) {
			t.Errorf("SessionApp = %+v, %v; want the ingress being deleted and no saved group", app, found)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCreateSessionIngressPermissions(t *testing.T) {
	t.Parallel()
	e := newAppSessions(t)
	session := e.session()
	in := ingressfrontend.CreateSessionIngressInput{SessionID: session, AppName: "jupyter"}
	want := func(what string, in ingressfrontend.CreateSessionIngressInput, kind errcode.Kind) {
		t.Helper()
		_, err := e.store.CreateSessionIngress(e.user, in)
		e.refused(refusal{name: what, session: session, err: err, kind: kind})
	}
	missing := ingressfrontend.CreateSessionIngressInput{SessionID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), AppName: "jupyter"}
	want("no permission", in, errcode.InvalidInput)
	want("missing session", missing, errcode.InvalidInput)
	if _, err := e.store.CreateSessionIngress(e.admin, missing); !errors.Is(err, errcode.NotFound) {
		t.Errorf("missing session as a superadmin = %v, want not found", err)
	}
	e.f.Grant(e.userID, e.project.Runtime(), entity.SessionKind{}.Type(), rbac.PermissionRead)
	want("the READ of the session", in, errcode.Forbidden)
	e.f.Grant(e.userID, e.project.Runtime(), entity.SessionKind{}.Type(), rbac.PermissionUpdate)
	want("no CREATE of an ingress", in, errcode.Forbidden)
	e.f.Grant(e.userID, e.project.Runtime(), ingress.Kind{}.Type(), rbac.PermissionCreate)
	if _, err := e.store.CreateSessionIngress(e.user, in); err != nil {
		t.Errorf("CreateSessionIngress with both = %v", err)
	}
}

// Of two creates for one app at the same time one succeeds. The test holds the row of the
// session until both wait for it, and they name groups of their own, so that nothing but the
// lock of the session refuses the second.
func TestCreateSessionIngressTwiceAtOnce(t *testing.T) {
	t.Parallel()
	e := newAppSessions(t)
	session := e.session()
	ctx := t.Context()
	holder, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `SELECT 1 FROM sessions WHERE id = $1 FOR UPDATE`, session.UUID()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for _, group := range []ingressgatewaygroup.IngressGatewayGroupID{e.public, e.private} {
		go func() {
			_, err := e.create(session, "jupyter", ingressfrontend.CreateInput{GroupID: group})
			done <- err
		}()
	}
	waiting := func() (n int) {
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for deadline := time.Now().Add(10 * time.Second); waiting() < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the creates do not wait for the row of the session")
		}
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	first, second := <-done, <-done
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, errcode.Conflict) {
		t.Errorf("two creates = %v, %v; want one to succeed and one conflict", first, second)
	}
	if n := e.rows(session); n != 1 {
		t.Errorf("ingresses = %d, want 1", n)
	}
}
