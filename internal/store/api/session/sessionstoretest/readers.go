package sessionstoretest

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/multitracer"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ListedPage is the page of the sessions of one parent.
type ListedPage struct {
	IDs   []entity.SessionID
	Total int
}

// PageList reads one page of the sessions of each parent of a ListContrast, in the order of
// Parents.
type PageList func(ctx context.Context, page query.Page) ([]ListedPage, error)

// ListContrast compares a session list of parents with Gate.Bulk, for users whose roles and
// shares differ.
type ListContrast struct {
	Op rbac.BulkOp
	// Parents are the listed parents. Each user holds the READ of every one.
	Parents []entity.RuntimeID
	// NewSession inserts a session of the project under the parent of the index.
	NewSession func(parent int, project entity.ProjectID) entity.SessionID
	// NewOtherSession inserts a session of the project under a parent that is not listed.
	NewOtherSession func(project entity.ProjectID)
	// List builds the list of a store over the pool.
	List func(pool *pgxpool.Pool) PageList
}

type contrastUser struct {
	name  string
	role  rbac.SystemRole
	setup func(entity.UserID)
	// want is the number of sessions the user may read over all the parents.
	want int
}

// Run requires every page of the list to hold the sessions Gate.Bulk allows each user among
// those of the parent, and no statement to read the sessions without the permission condition.
func (c ListContrast) Run(f *Fixture) {
	t := f.T
	t.Helper()
	domain, otherDomain := f.Domain(), f.Domain()
	team, second, personal, abroad := f.Project(domain), f.Project(domain), f.Project(domain), f.Project(otherDomain)
	all := make([][]entity.RuntimeID, len(c.Parents))
	add := func(parent int, project entity.ProjectID) entity.SessionID {
		id := c.NewSession(parent, project)
		all[parent] = append(all[parent], id.Runtime())
		return id
	}
	// The first parent: two of team, one each of second, abroad and personal. Each other
	// parent: one of team.
	add(0, team)
	add(0, team)
	inSecond := add(0, second)
	inAbroad := add(0, abroad)
	add(0, personal)
	for i := 1; i < len(c.Parents); i++ {
		add(i, team)
	}
	for _, p := range []entity.ProjectID{team, second, abroad, personal} {
		c.NewOtherSession(p)
	}
	extra := len(c.Parents) - 1

	sessionType := entity.SessionKind{}.Type()
	grantEveryBit := func(user entity.UserID, scope entity.RuntimeID) {
		for _, bit := range []rbac.Permission{rbac.PermissionCreate, rbac.PermissionRead, rbac.PermissionUpdate} {
			f.Grant(user, scope, sessionType, bit)
		}
	}
	share := func(session entity.SessionID, user entity.UserID, bit rbac.Permission) {
		f.Share(session.Runtime(), user, bit)
		grantEveryBit(user, user.Runtime())
	}
	users := []contrastUser{
		{"project member", rbac.User, func(u entity.UserID) {
			f.Member(u, team)
			f.Grant(u, team.Runtime(), sessionType, rbac.PermissionRead)
		}, 2 + extra},
		{"project admin", rbac.User, func(u entity.UserID) { grantEveryBit(u, second.Runtime()) }, 1},
		{"domain admin", rbac.User, func(u entity.UserID) { grantEveryBit(u, domain.Runtime()) }, 4 + extra},
		{"personal session owner", rbac.User, func(u entity.UserID) { grantEveryBit(u, personal.Runtime()) }, 1},
		{"shared with READ", rbac.User, func(u entity.UserID) { share(inAbroad, u, rbac.PermissionRead) }, 1},
		{"shared under a cap without READ", rbac.User, func(u entity.UserID) { share(inSecond, u, rbac.PermissionUpdate) }, 0},
		{"shared under a cap of no bit", rbac.User, func(u entity.UserID) { share(inSecond, u, 0) }, 0},
		{"no role", rbac.User, func(entity.UserID) {}, 0},
		{"role that is not ready", rbac.User, func(u entity.UserID) {
			grantEveryBit(u, team.Runtime())
			f.exec(`UPDATE roles SET state = 'deleted', deleted_at = now()
				WHERE id IN (SELECT role_id FROM role_user_relations WHERE user_id = @user)`, named{"user": u.UUID()})
		}, 0},
		{"monitor", rbac.Monitor, func(entity.UserID) {}, 5 + extra},
		{"superadmin", rbac.Superadmin, func(entity.UserID) {}, 5 + extra},
	}

	gate := f.Gate()
	tracer := &statementTracer{}
	cfg := f.Pool.Config().Copy()
	// The tracer of the pool stays, which dbtest.New adds to see the statements.
	if own := cfg.ConnConfig.Tracer; own != nil {
		cfg.ConnConfig.Tracer = multitracer.New(own, tracer)
	} else {
		cfg.ConnConfig.Tracer = tracer
	}
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	// Only the reads of the users the permission graph decides go through the traced pool: the
	// others have no condition.
	decided, direct := c.List(traced), c.List(f.Pool)

	for _, u := range users {
		t.Run(u.name, func(t *testing.T) {
			id := f.User(domain)
			u.setup(id)
			// Granted last: the role above that is not ready leaves these out.
			for _, p := range c.Parents {
				f.Grant(id, p, p.Type, rbac.PermissionRead)
			}
			ctx := Actor(id, u.role)

			allowed := make([][]entity.RuntimeID, len(c.Parents))
			count := 0
			for i := range c.Parents {
				err := pgx.BeginFunc(ctx, f.Pool, func(tx pgx.Tx) error {
					d, err := gate.Bulk(ctx, tx, c.Op, all[i])
					allowed[i] = d.Allowed
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
				count += len(allowed[i])
			}
			if count != u.want {
				t.Fatalf("Bulk allowed %d sessions, want %d", count, u.want)
			}

			list := direct
			if u.role == rbac.User {
				list = decided
			}
			listed := make([][]entity.RuntimeID, len(c.Parents))
			limit := 2
			for offset, more := 0, true; more; offset += limit {
				pages, err := list(ctx, query.Page{Limit: &limit, Offset: &offset})
				if err != nil || len(pages) != len(c.Parents) {
					t.Fatalf("list = %+v, %v", pages, err)
				}
				more = false
				for i, p := range pages {
					want := len(allowed[i])
					if p.Total != want || len(p.IDs) != max(0, min(limit, want-offset)) {
						t.Fatalf("parent %d at %d = %+v, want a page of a total of %d", i, offset, p, want)
					}
					for _, s := range p.IDs {
						listed[i] = append(listed[i], s.Runtime())
					}
					more = more || offset+limit < want
				}
			}
			byID := func(x, y entity.RuntimeID) int { return bytes.Compare(x.UUID[:], y.UUID[:]) }
			for i := range c.Parents {
				slices.SortFunc(listed[i], byID)
				slices.SortFunc(allowed[i], byID)
				if !slices.Equal(listed[i], allowed[i]) {
					t.Errorf("parent %d listed %v, Bulk allows %v", i, listed[i], allowed[i])
				}
			}
		})
	}
	tracer.assertSessionsDecidedInPlace(t)
}

// statementTracer keeps every statement a pool sends.
type statementTracer struct {
	mu   sync.Mutex
	sent []pgx.TraceQueryStartData
}

func (s *statementTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, d)
	return ctx
}

func (*statementTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// assertSessionsDecidedInPlace requires every statement that names the sessions table to carry
// the permission condition, and no gate query to name sessions.
func (s *statementTracer) assertSessionsDecidedInPlace(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	conditioned := 0
	for _, d := range s.sent {
		if strings.Contains(d.SQL, `"sessions"`) || strings.Contains(d.SQL, "FROM sessions") {
			if !strings.Contains(d.SQL, "entity_memberships") {
				t.Errorf("sessions are read without the permission condition: %s", d.SQL)
			}
			conditioned++
		}
		for _, arg := range d.Args {
			if types, ok := arg.([]string); ok && slices.Contains(types, "session") {
				t.Errorf("the gate decides sessions one by one: %s", d.SQL)
			}
		}
	}
	if conditioned == 0 {
		t.Error("no statement reads the sessions with the permission condition")
	}
}
