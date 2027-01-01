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
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// insertDomainUser adds a user in state to the domain, with its permission graph node, in tx.
func insertDomainUser(t *testing.T, tx pgx.Tx, d entity.DomainID, state string) entity.UserID {
	t.Helper()
	var id uuid.UUID
	err := tx.QueryRow(t.Context(), `WITH up AS (INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('up-'||gen_random_uuid()::text, 0, 0, 0, 0) RETURNING name),
		rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, deleted_at)
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $1, 'user', up.name, false, rp.id, sp.id, $2::varchar,
		       CASE WHEN $2::varchar = 'ready' THEN NULL ELSE now() END
		FROM up, rp, sp RETURNING id`, d.UUID(), state).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	u := entity.NewID[entity.UserKind](id)
	if err := graph.New().ProvisionGlobal(t.Context(), tx, u.Runtime()); err != nil {
		t.Fatal(err)
	}
	return u
}

func addDomainUser(t *testing.T, pool *pgxpool.Pool, d entity.DomainID, state string) entity.UserID {
	t.Helper()
	var u entity.UserID
	if err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		u = insertDomainUser(t, tx, d, state)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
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
	s, e := newCreateStoreOn(t, pool, true)
	admin := provisionUser(t, pool, e.ctx)
	preset := autoAssignPreset(t, pool)
	live := []entity.UserID{admin, addDomainUser(t, pool, e.domain, "ready"), addDomainUser(t, pool, e.domain, "ready")}
	deleted := addDomainUser(t, pool, e.domain, "deleted")
	other := addDomainUser(t, pool, newDomain(t, pool), "ready")

	p, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "store-" + suffix(), Type: project.KindModelStore})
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
	s, e := newCreateStoreOn(t, pool, true)
	preset := autoAssignPreset(t, pool)
	u := addDomainUser(t, pool, e.domain, "ready")

	p, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "general-" + suffix()})
	require.NoError(t, err)
	require.Equal(t, project.KindGeneral, p.Type)
	wantMember(t, pool, membership{project: p.ID, user: u, role: presetRole(t, pool, p.ID, preset)})
}

func TestCreateOfAPersonalProjectIsRejected(t *testing.T) {
	s, e := newCreateStore(t)
	_, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "p-" + suffix(), Type: project.KindPersonal})
	var ec *errcode.Error
	if !errors.As(err, &ec) || ec.Kind != errcode.InvalidInput {
		t.Fatalf("err = %v, want invalid input", err)
	}
}

// A transaction holds the lock a user create holds: the create of a model store waits for it and
// then takes the user it added.
func TestCreateOfAModelStoreWaitsForAUserCreateOfTheDomain(t *testing.T) {
	pool := dbtest.New(t)
	s, e := newCreateStoreOn(t, pool, true)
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
		p, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "store-" + suffix(), Type: project.KindModelStore})
		created <- result{p, err}
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	late := insertDomainUser(t, tx, e.domain, "ready")
	require.NoError(t, tx.Commit(ctx))

	got := <-created
	require.NoError(t, got.err)
	wantMember(t, pool, membership{project: got.p.ID, user: late, role: presetRole(t, pool, got.p.ID, preset), member: true})
}
