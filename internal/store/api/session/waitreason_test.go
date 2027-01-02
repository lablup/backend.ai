package sessionstore_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// waitWorld is the rows of the wait reason tests and the viewer that reads them.
type waitWorld struct {
	f      *sessionstoretest.Fixture
	domain entity.DomainID
	group  entity.ResourceGroupID
	viewer entity.UserID
}

// waiting is a session to insert with the reason of its wait; the empty state is pending, and
// the empty kind is no reason.
type waiting struct {
	project entity.ProjectID
	owner   entity.UserID
	state   string
	kind    session.WaitKind
	scope   string
	depends *entity.SessionID
}

// project inserts a project whose sessions the viewer reads.
func (w waitWorld) project() entity.ProjectID {
	p := w.f.Project(w.domain)
	w.f.Grant(w.viewer, p.Runtime(), session.Type(), rbac.PermissionRead)
	return p
}

func (w waitWorld) session(s waiting) entity.SessionID {
	f := w.f
	f.T.Helper()
	if s.owner == (entity.UserID{}) {
		s.owner = f.User(w.domain)
	}
	if s.state == "" {
		s.state = "pending"
	}
	id := f.Session(sessionstoretest.SessionSpec{Project: s.project, User: s.owner, Group: w.group, State: s.state})
	if s.kind == "" {
		return id
	}
	var depends, scope any
	if s.depends != nil {
		depends = s.depends.UUID()
	}
	if s.scope != "" {
		scope = s.scope
	}
	if _, err := f.Pool.Exec(f.T.Context(), `INSERT INTO session_wait_reasons (session_id, kind, message, depends_on, limit_scope) VALUES ($1, $2, 'why', $3, $4)`,
		id.UUID(), string(s.kind), depends, scope); err != nil {
		f.T.Fatal(err)
	}
	return id
}

// policy inserts a resource policy the viewer reads when readable is true.
func (w waitWorld) policy(readable bool) entity.ResourcePolicyID {
	p := w.f.Policy("UNLIMITED")
	w.f.Provision(p.Runtime())
	if readable {
		w.f.Grant(w.viewer, p.Runtime(), resourcepolicy.Type(), rbac.PermissionRead)
	}
	return p
}

func (w waitWorld) store(pool *pgxpool.Pool) *sessionstore.Store {
	w.f.T.Helper()
	store, err := sessionstore.New(sessionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: w.f.Gate(), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   &waker{},
	})
	if err != nil {
		w.f.T.Fatal(err)
	}
	return store
}

// A reason is read with the kind for every session the viewer reads, and with the message only
// when the viewer may read what it names. Its statements do not grow with the sessions.
func TestDetailsReadsWaitReasons(t *testing.T) {
	pool := dbtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	w := waitWorld{f: f, domain: f.Domain(), group: f.Group("wait")}
	w.viewer = f.User(w.domain)
	project := w.project()
	visible := w.session(waiting{project: project})
	hidden := w.session(waiting{project: f.Project(w.domain)})

	// A user limit: the policy of every resource group and the one of the group of the session.
	userLimit := func(all, group bool) entity.SessionID {
		owner := f.User(w.domain)
		f.SetPolicy(owner.Runtime(), w.policy(all))
		f.AssignPolicy(owner.Runtime(), w.group, w.policy(group))
		return w.session(waiting{project: project, owner: owner, kind: session.WaitResourceLimit, scope: "user"})
	}
	projectLimit := w.project()
	f.SetPolicy(projectLimit.Runtime(), w.policy(true))
	f.AssignPolicy(projectLimit.Runtime(), w.group, w.policy(true))
	hiddenProjectLimit := w.project()
	f.SetPolicy(hiddenProjectLimit.Runtime(), w.policy(false))
	groupHiddenProjectLimit := w.project()
	f.SetPolicy(groupHiddenProjectLimit.Runtime(), w.policy(true))
	f.AssignPolicy(groupHiddenProjectLimit.Runtime(), w.group, w.policy(false))
	// A domain limit: the policy of every resource group and, when group is given, the one of
	// the group of the session.
	domainLimit := func(all bool, group ...bool) entity.SessionID {
		d := waitWorld{f: f, domain: f.Domain(), group: w.group, viewer: w.viewer}
		f.SetPolicy(d.domain.Runtime(), w.policy(all))
		for _, readable := range group {
			f.AssignPolicy(d.domain.Runtime(), w.group, w.policy(readable))
		}
		return d.session(waiting{project: d.project(), kind: session.WaitSessionLimit, scope: "domain"})
	}

	shown := map[string]entity.SessionID{
		"visible dependency": w.session(waiting{project: project, kind: session.WaitDependency, depends: &visible}),
		"visible failed":     w.session(waiting{project: project, kind: session.WaitDependencyFailed, depends: &visible}),
		"start time":         w.session(waiting{project: project, kind: session.WaitStartTime}),
		"no agent":           w.session(waiting{project: project, kind: session.WaitNoAgent}),
		"user policies":      userLimit(true, true),
		"project policies":   w.session(waiting{project: projectLimit, kind: session.WaitSessionLimit, scope: "project"}),
		"domain policy":      domainLimit(true),
		"domain policies":    domainLimit(true, true),
	}
	masked := map[string]entity.SessionID{
		"hidden dependency":           w.session(waiting{project: project, kind: session.WaitDependency, depends: &hidden}),
		"hidden failed":               w.session(waiting{project: project, kind: session.WaitDependencyFailed, depends: &hidden}),
		"purged dependency":           w.session(waiting{project: project, kind: session.WaitDependency}),
		"hidden user policy":          userLimit(false, true),
		"hidden group policy":         userLimit(true, false),
		"hidden project":              w.session(waiting{project: hiddenProjectLimit, kind: session.WaitResourceLimit, scope: "project"}),
		"hidden domain":               domainLimit(false),
		"hidden project group policy": w.session(waiting{project: groupHiddenProjectLimit, kind: session.WaitResourceLimit, scope: "project"}),
		"hidden domain group policy":  domainLimit(true, false),
		"no applicable policy":        w.session(waiting{project: project, kind: session.WaitResourceLimit, scope: "project"}),
	}
	none := map[string]entity.SessionID{
		"running with a row": w.session(waiting{project: project, state: "running", kind: session.WaitNoAgent}),
		"pending, no reason": visible,
	}

	count := &statements{}
	cfg := pool.Config().Copy()
	dbtest.Trace(cfg, count)
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	store := w.store(traced)
	read := func(ids ...entity.SessionID) map[entity.SessionID]*session.WaitReason {
		t.Helper()
		res, err := store.Details(sessionstoretest.Actor(w.viewer, rbac.User), ids)
		if err != nil || len(res.Failed) != 0 {
			t.Fatalf("Details = %+v, %v", res, err)
		}
		out := map[entity.SessionID]*session.WaitReason{}
		for _, d := range res.Successes {
			out[d.SessionID] = d.WaitReason
		}
		return out
	}

	var all []entity.SessionID
	for _, set := range []map[string]entity.SessionID{shown, masked, none} {
		for _, id := range set {
			all = append(all, id)
		}
	}
	got := read(all...)
	for name, id := range shown {
		if r := got[id]; r == nil || r.Message == nil || *r.Message != "why" {
			t.Errorf("%s = %+v, want the message", name, r)
		}
	}
	for name, id := range masked {
		if r := got[id]; r == nil || r.Kind == "" || r.Message != nil {
			t.Errorf("%s = %+v, want the kind alone", name, r)
		}
	}
	for name, id := range none {
		if r := got[id]; r != nil {
			t.Errorf("%s = %+v, want no reason", name, r)
		}
	}

	count.take()
	read(shown["visible dependency"], shown["user policies"])
	two := count.take()
	read(all...)
	if every := count.take(); two == 0 || every != two {
		t.Errorf("statements: %d for two sessions, %d for all", two, every)
	}

	denied, err := store.Details(sessionstoretest.Actor(f.User(w.domain), rbac.User), []entity.SessionID{shown["no agent"]})
	if err != nil || len(denied.Successes) != 0 || len(denied.Failed) != 1 {
		t.Errorf("without READ of the session = %+v, %v", denied, err)
	}
}
