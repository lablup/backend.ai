package sessiontemplatestore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	sessiontemplatestore "github.com/lablup/backend.ai/internal/store/api/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

type recorder struct{}

func (r *recorder) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool   *pgxpool.Pool
	store  *sessiontemplatestore.Store
	admin  context.Context
	userID entity.UserID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	singletons, err := rbacstore.LoadSingletons(ctx, pool)
	require.NoError(t, err)
	wake, err := wakeup.New(pool, wakeup.Options{})
	require.NoError(t, err)
	store, err := sessiontemplatestore.New(sessiontemplatestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: &recorder{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	require.NoError(t, err)
	e := &env{pool: pool, store: store}
	domain, user := e.addUser(t)
	_ = domain
	e.userID = entity.NewID[entity.UserKind](user)
	c := requestctx.WithRequestID(context.Background(), "request-1")
	c = requestctx.WithClientIP(c, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: e.userID, Role: rbac.Superadmin}
	e.admin = requestctx.WithActor(c, requestctx.UserActor(u, u))
	return e
}

// addUser inserts a domain and a ready user of it, each with its own policies.
func (e *env) addUser(t *testing.T) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	var domainID, userID uuid.UUID
	policy := "p-" + uuid.Must(uuid.NewV7()).String()
	require.NoError(t, e.pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||gen_random_uuid()::text, 'ready') RETURNING id`).Scan(&domainID))
	_, err := e.pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1, 0, 0, 0, 0)`, policy)
	require.NoError(t, err)
	require.NoError(t, e.pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $1, 'user', $2, false, rp.id, sp.id FROM rp, sp RETURNING id`, domainID, policy).Scan(&userID))
	// Without its node a create under the user or the domain is rejected with `no node for`.
	require.NoError(t, pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionGlobal(ctx, tx, entity.NewID[entity.DomainKind](domainID).Runtime()); err != nil {
			return err
		}
		return graph.New().ProvisionGlobal(ctx, tx, entity.NewID[entity.UserKind](userID).Runtime())
	}))
	return domainID, userID
}

func (e *env) addSlot(t *testing.T, name string) {
	t.Helper()
	_, err := e.pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT DO NOTHING`, name)
	require.NoError(t, err)
}

// grantUserScope gives the user a role of its own scope that holds the bits on the templates.
func (e *env) grantUserScope(t *testing.T, bits ...rbac.Permission) {
	t.Helper()
	ctx := t.Context()
	var role uuid.UUID
	require.NoError(t, e.pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('owner-'||gen_random_uuid()::text, 'custom', 'ready', 'user', $1) RETURNING id`, e.userID.UUID()).Scan(&role))
	for _, b := range bits {
		_, err := e.pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
			role, string(sessiontemplate.Type()), int16(b))
		require.NoError(t, err)
	}
	_, err := e.pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, e.userID.UUID(), role)
	require.NoError(t, err)
}

func ptr[T any](v T) *T { return &v }

func input(name string) sessiontemplate.CreateInput {
	return sessiontemplate.CreateInput{
		Name: name, SessionType: sessiontemplate.SessionBatch, ClusterMode: sessiontemplate.ClusterSingleNode, Tag: ptr("tag"),
		KernelGroups: []sessiontemplate.KernelGroup{{
			Role: "main", ReplicaCount: 1, StartupCommand: ptr("run"), Shmem: ptr(int64(64)),
			Environ:       []sessiontemplate.Environ{{Key: "B", Value: "2"}, {Key: "A", Value: "1"}},
			ResourceSlots: []sessiontemplate.Slot{{SlotName: "cpu", Quantity: "2"}},
		}},
	}
}

func TestCreateThenGetReturnsTheChildren(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	made, err := e.store.Create(e.admin, input("first"))
	require.NoError(t, err)
	require.Equal(t, e.userID, made.UserID)
	require.Equal(t, lifecycle.StateReady, made.State)
	got, err := e.store.Get(e.admin, made.ID)
	require.NoError(t, err)
	require.Len(t, got.KernelGroups, 1)
	g := got.KernelGroups[0]
	require.Equal(t, "main", g.Role)
	require.Equal(t, []sessiontemplate.Environ{{Key: "A", Value: "1"}, {Key: "B", Value: "2"}}, g.Environ)
	require.Len(t, g.ResourceSlots, 1)
	require.Equal(t, "cpu", g.ResourceSlots[0].SlotName)
}

func TestCreateWithAnUnknownSlotIsInvalid(t *testing.T) {
	e := newEnv(t)
	in := input("unknown-slot")
	in.KernelGroups[0].ResourceSlots = []sessiontemplate.Slot{{SlotName: "no-such-slot", Quantity: "1"}}
	_, err := e.store.Create(e.admin, in)
	var ec *errcode.Error
	require.ErrorAs(t, err, &ec)
	require.Equal(t, errcode.InvalidInput, ec.Kind)
}

func TestUpdateReplacesTheKernelGroups(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	made, err := e.store.Create(e.admin, input("update"))
	require.NoError(t, err)
	groups := []sessiontemplate.KernelGroup{{Role: "main", ReplicaCount: 1}, {Role: "sub", ReplicaCount: 3}}
	got, err := e.store.Update(e.admin, made.ID, sessiontemplate.UpdateInput{Name: ptr("renamed"), KernelGroups: groups})
	require.NoError(t, err)
	require.Equal(t, "renamed", got.Name)
	require.Len(t, got.KernelGroups, 2)
	require.Empty(t, got.KernelGroups[0].Environ)
	require.Equal(t, "tag", *got.Tag)
}

func TestSoftDeleteRestoreAndPurge(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	made, err := e.store.Create(e.admin, input("lifetime"))
	require.NoError(t, err)

	_, err = e.store.Purge(e.admin, made.ID)
	var ec *errcode.Error
	require.ErrorAs(t, err, &ec)
	require.Equal(t, errcode.Conflict, ec.Kind)

	deleted, err := e.store.SoftDelete(e.admin, made.ID)
	require.NoError(t, err)
	require.Equal(t, lifecycle.StateDeleted, deleted.State)
	require.NotNil(t, deleted.DeletedAt)

	_, err = e.store.Update(e.admin, made.ID, sessiontemplate.UpdateInput{Name: ptr("x")})
	require.ErrorAs(t, err, &ec)
	require.Equal(t, errcode.Conflict, ec.Kind)
	require.Equal(t, "session-template_update_conflict", ec.Code())
	require.Equal(t, "the session template is deleted", ec.Msg)

	restored, err := e.store.Restore(e.admin, made.ID)
	require.NoError(t, err)
	require.Equal(t, lifecycle.StateReady, restored.State)

	_, err = e.store.SoftDelete(e.admin, made.ID)
	require.NoError(t, err)
	_, err = e.store.Purge(e.admin, made.ID)
	require.NoError(t, err)
	_, err = e.store.Get(e.admin, made.ID)
	require.ErrorAs(t, err, &ec)
	require.Equal(t, errcode.NotFound, ec.Kind)
	var groups int
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT count(*) FROM session_template_kernel_groups WHERE session_template_id = $1`, made.ID.UUID()).Scan(&groups))
	require.Zero(t, groups)
}

func TestSearchReturnsTheReadyTemplatesByDefault(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	name := "search-" + uuid.Must(uuid.NewV7()).String()
	ready, err := e.store.Create(e.admin, input(name+"-ready"))
	require.NoError(t, err)
	gone, err := e.store.Create(e.admin, input(name+"-gone"))
	require.NoError(t, err)
	_, err = e.store.SoftDelete(e.admin, gone.ID)
	require.NoError(t, err)

	filter := sessiontemplate.Filter{Name: &query.StringFilter{Contains: ptr(name)}}
	res, err := e.store.GlobalSearch(e.admin, sessiontemplate.SearchInput{Filter: filter, Page: query.Page{Limit: ptr(10)}})
	require.NoError(t, err)
	require.Len(t, res.Items, 1)
	require.Equal(t, ready.ID, res.Items[0].ID)
	require.Len(t, res.Items[0].KernelGroups, 1)

	state := query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateReady, lifecycle.StateDeleted}}
	filter.State = &state
	res, err = e.store.GlobalSearch(e.admin, sessiontemplate.SearchInput{Filter: filter, Page: query.Page{Limit: ptr(10)}})
	require.NoError(t, err)
	require.Len(t, res.Items, 2)
}

func TestScopedSearchAndMySearchReadTheTemplatesOfTheScopes(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	name := "scoped-" + uuid.Must(uuid.NewV7()).String()
	mine, err := e.store.Create(e.admin, input(name+"-mine"))
	require.NoError(t, err)
	otherDomain, otherUser := e.addUser(t)
	_ = otherDomain
	other := entity.NewID[entity.UserKind](otherUser)
	theirs := input(name + "-theirs")
	theirs.UserID = &other
	_, err = e.store.Create(e.admin, theirs)
	require.NoError(t, err)

	filter := sessiontemplate.Filter{Name: &query.StringFilter{Contains: ptr(name)}}
	page := query.Page{Limit: ptr(10)}
	res, err := e.store.ScopedSearch(e.admin, []sessiontemplate.Scope{sessiontemplate.UserScope(e.userID)}, sessiontemplate.SearchInput{Filter: filter, Page: page})
	require.NoError(t, err)
	require.Len(t, res.Items, 1)
	require.Equal(t, mine.ID, res.Items[0].ID)
	require.Len(t, res.Items[0].KernelGroups, 1)

	res, err = e.store.MySearch(e.admin, sessiontemplate.SearchInput{Filter: filter, Page: page})
	require.NoError(t, err)
	require.Len(t, res.Items, 1)

	res, err = e.store.ScopedSearch(e.admin, []sessiontemplate.Scope{sessiontemplate.DomainScope(mine.DomainID), sessiontemplate.UserScope(other)},
		sessiontemplate.SearchInput{Filter: filter, Page: page})
	require.NoError(t, err)
	require.Len(t, res.Items, 2)
}

func TestOrdersUseAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := sessiontemplatestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// A user who can update the template cannot name a resource group the user cannot read. The
// same user updates the template when the update names no reference.
func TestUpdateNeedsTheReadOfWhatItNames(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	made, err := e.store.Create(e.admin, input("references"))
	require.NoError(t, err)
	var profile, group uuid.UUID
	require.NoError(t, e.pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp-'||gen_random_uuid()::text, 'fifo', '{}') RETURNING id`).Scan(&profile))
	require.NoError(t, e.pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg-'||gen_random_uuid()::text, $1) RETURNING id`, profile).Scan(&group))

	// The UPDATE of a template is judged by a role of the scope the template belongs to, the
	// user, and does not come from a higher scope.
	e.grantUserScope(t, rbac.PermissionUpdate)
	u := requestctx.ActorUser{ID: e.userID, Role: rbac.User}
	plain := requestctx.WithActor(e.admin, requestctx.UserActor(u, u))
	named := sessiontemplate.UpdateInput{ResourceGroupID: patch.Set(entity.NewID[entity.ResourceGroupKind](group))}

	_, err = e.store.Update(plain, made.ID, named)
	require.ErrorIs(t, err, errcode.Forbidden)
	res, err := e.store.PartialBulkUpdate(plain, []sessiontemplate.UpdateItem{{ID: made.ID, Input: named}})
	require.NoError(t, err)
	require.Empty(t, res.Successes)
	require.Len(t, res.Failed, 1)
	require.ErrorIs(t, res.Failed[0].Err, errcode.Forbidden)

	plainInput := sessiontemplate.UpdateInput{Name: ptr("renamed")}
	got, err := e.store.Update(plain, made.ID, plainInput)
	require.NoError(t, err)
	require.Equal(t, "renamed", got.Name)
}
