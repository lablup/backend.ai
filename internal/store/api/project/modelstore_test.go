package projectstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// insertLateUser adds a user to the domain in tx, as a user create that has not committed does.
// seed.NewUser commits in a transaction of its own.
func insertLateUser(t *testing.T, tx pgx.Tx, d entity.DomainID) entity.UserID {
	t.Helper()
	var id uuid.UUID
	err := tx.QueryRow(t.Context(), `INSERT INTO users (username, email, domain_id, role, sudo_session_enabled, resource_policy_id, storage_policy_id, state)
		SELECT 'late-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $1, 'user', false, rp.id, sp.id, 'ready'
		FROM resource_policies rp, storage_policies sp WHERE rp.is_user_default AND sp.is_user_default RETURNING id`, d.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	u := entity.NewID[entity.UserKind](id)
	if err := graph.New().ProvisionGlobal(t.Context(), tx, u.Runtime()); err != nil {
		t.Fatal(err)
	}
	return u
}

// addDeletedUser adds a soft deleted user to the domain. seed makes ready users only.
func addDeletedUser(t *testing.T, pool *pgxpool.Pool, d entity.DomainID) entity.UserID {
	t.Helper()
	u := seed.NewUser(t, pool, seed.User{Domain: d})
	_, err := pool.Exec(t.Context(), `UPDATE users SET state = 'deleted', deleted_at = now() WHERE id = $1`, u.UUID())
	require.NoError(t, err)
	return u
}

// provisionUser gives a user the permission graph node a user create makes.
func provisionUser(t *testing.T, pool *pgxpool.Pool, ctx context.Context) entity.UserID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM users LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	u := entity.NewID[entity.UserKind](id)
	if err := dbtest.InTx(t, pool, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(ctx, tx, u.Runtime()) }); err != nil {
		t.Fatal(err)
	}
	return u
}

// membership is what wantMember expects of one user of a project.
type membership struct {
	project entity.ProjectID
	user    entity.UserID
	role    uuid.UUID
	member  bool
}

// wantMember checks whether the project holds the user itself, with a READ share, the user has
// the auto_assign role, or neither.
func wantMember(t *testing.T, pool *pgxpool.Pool, m membership) {
	t.Helper()
	p, u, role, want := m.project, m.user, m.role, m.member
	var members []uuid.UUID
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) (err error) {
		members, err = graph.New().DirectMembers(t.Context(), tx, p.Runtime(), []entity.RuntimeID{u.Runtime()})
		return err
	})
	require.NoError(t, err)
	var roles int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM role_user_relations WHERE user_id = $1 AND role_id = $2`, u.UUID(), role).Scan(&roles))
	if (len(members) > 0) != want || (roles > 0) != want {
		t.Errorf("user %s: direct members = %d, roles = %d, member want %v", u, len(members), roles, want)
	}
	if !want {
		return
	}
	var readShare bool
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT em.capped AND
		(SELECT count(*) = 1 AND bool_and(c.permission = 1 AND c.all_fields) FROM entity_membership_caps c WHERE c.membership_id = em.id)
		FROM entity_memberships em
		JOIN virtual_entities p ON p.id = em.virtual_entity_id
		JOIN virtual_entities u ON u.id = em.member_entity_id
		WHERE p.entity_type = 'project' AND p.entity_id = $1 AND u.entity_type = 'user' AND u.entity_id = $2`, p.UUID(), u.UUID()).Scan(&readShare))
	require.True(t, readShare, "user %s holds no READ share", u)
}

// autoAssignPreset adds a preset of the project type that every member gets.
func autoAssignPreset(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO role_presets (name, scope_type, auto_assign) VALUES ($1, 'project', true) RETURNING id`, "member-"+suffix()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func presetRole(t *testing.T, pool *pgxpool.Pool, p entity.ProjectID, preset uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT id FROM roles WHERE scope_type = 'project' AND scope_id = $1 AND role_preset_id = $2`, p.UUID(), preset).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// listing is the project that the project list of a user has alone.
type listing struct {
	ctx     context.Context
	user    entity.UserID
	project entity.ProjectID
}

func inProjectList(t *testing.T, s *projectstore.Store, l listing) {
	t.Helper()
	res, err := s.ScopedSearch(l.ctx, []project.Scope{project.UserScope(l.user)}, project.SearchInput{})
	require.NoError(t, err)
	require.Len(t, res.Items, 1)
	require.Equal(t, l.project, res.Items[0].ID)
}

func TestCreateOfAModelStoreTakesTheLiveUsersOfTheDomain(t *testing.T) {
	pool := dbtest.New(t)
	s, e := newCreateStoreOn(t, pool, false)
	admin := provisionUser(t, pool, e.ctx)
	preset := autoAssignPreset(t, pool)
	live := []entity.UserID{admin, seed.NewUser(t, pool, seed.User{Domain: e.domain}), seed.NewUser(t, pool, seed.User{Domain: e.domain})}
	deleted := addDeletedUser(t, pool, e.domain)
	other := seed.NewUser(t, pool, seed.User{Domain: seed.NewDomain(t, pool, seed.Domain{})})

	p, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "store-" + suffix(), Type: new(project.KindModelStore)})
	require.NoError(t, err)
	require.Equal(t, project.KindModelStore, p.Type)

	role := presetRole(t, pool, p.ID, preset)
	for _, u := range live {
		wantMember(t, pool, membership{project: p.ID, user: u, role: role, member: true})
		inProjectList(t, s, listing{ctx: e.ctx, user: u, project: p.ID})
	}
	wantMember(t, pool, membership{project: p.ID, user: deleted, role: role})
	wantMember(t, pool, membership{project: p.ID, user: other, role: role})
}

func TestCreateWithNoTypeMakesAGeneralProjectThatNoUserJoins(t *testing.T) {
	pool := dbtest.New(t)
	s, e := newCreateStoreOn(t, pool, false)
	preset := autoAssignPreset(t, pool)
	u := seed.NewUser(t, pool, seed.User{Domain: e.domain})

	p, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "general-" + suffix()})
	require.NoError(t, err)
	require.Equal(t, project.KindGeneral, p.Type)
	wantMember(t, pool, membership{project: p.ID, user: u, role: presetRole(t, pool, p.ID, preset)})
}

func TestCreateOfAPersonalProjectIsRejected(t *testing.T) {
	s, e := newCreateStore(t)
	_, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "p-" + suffix(), Type: new(project.KindPersonal)})
	var ec *errcode.Error
	if !errors.As(err, &ec) || ec.Kind != errcode.InvalidInput {
		t.Fatalf("err = %v, want invalid input", err)
	}
}

// A transaction holds the lock a user create holds: the create of a model store waits for it and
// then takes the user it added.
func TestCreateOfAModelStoreWaitsForAUserCreateOfTheDomain(t *testing.T) {
	pool := dbtest.New(t)
	s, e := newCreateStoreOn(t, pool, false)
	provisionUser(t, pool, e.ctx)
	preset := autoAssignPreset(t, pool)
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(ctx, `SELECT FROM domains WHERE id = $1 FOR SHARE`, e.domain.UUID())
	require.NoError(t, err)

	type result struct {
		p   project.Project
		err error
	}
	created := make(chan result, 1)
	go func() {
		p, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "store-" + suffix(), Type: new(project.KindModelStore)})
		created <- result{p, err}
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	late := insertLateUser(t, tx, e.domain)
	require.NoError(t, tx.Commit(ctx))

	got := <-created
	require.NoError(t, got.err)
	wantMember(t, pool, membership{project: got.p.ID, user: late, role: presetRole(t, pool, got.p.ID, preset), member: true})
}
