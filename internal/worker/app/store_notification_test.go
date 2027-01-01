package app_test

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	notificationrulestore "github.com/lablup/backend.ai/internal/store/api/notificationrule"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	workernotification "github.com/lablup/backend.ai/internal/store/worker/notification"
)

func storeCtxOf(user entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// addStoreUser makes a ready user in a new domain, which the foreign key of created_by needs.
func addStoreUser(t *testing.T, pool *pgxpool.Pool) entity.UserID {
	t.Helper()
	name := "u" + uuid.Must(uuid.NewV7()).String()[24:]
	if _, err := pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `WITH d AS (INSERT INTO domains (name, state) VALUES ($1::text, 'ready') RETURNING id),
		rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text || '@example.com', d.id, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM d, rp, sp
		RETURNING id`, name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// provisionStoreNode makes the graph node of a row inserted by hand, owned and governed by the global
// scope as a created row is.
func provisionStoreNode(t *testing.T, pool *pgxpool.Pool, global, id entity.RuntimeID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{global}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// storeSession makes a session row. The foreign keys are off while it is inserted.
func storeSession(t *testing.T, pool *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(t.Context(), `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := conn.Exec(t.Context(), `RESET session_replication_role`); err != nil {
			t.Error(err)
		}
	}()
	id, ref := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	_, err = conn.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, priority, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
		VALUES ($1, $2, 'interactive', 0, 0, 1, $3, $3, 'running', 'strict', '{}', 'running', now(), now())`, id, name, ref)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// A rule made through the store is read by the sender of the worker: the session that starts
// after it is a delivery with the values of its message.
func TestTheWorkerSendsARuleOfTheStore(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	store, err := notificationrulestore.New(notificationrulestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: storeDropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	channel := uuid.Must(uuid.NewV7())
	if _, err := pool.Exec(t.Context(), `INSERT INTO notification_channels (id, name, type, settings, enabled) VALUES ($1, 'c', 'webhook', '{"url":"http://example.com"}', true)`, channel); err != nil {
		t.Fatal(err)
	}
	cid := entity.NewID[entity.NotificationChannelKind](channel)
	provisionStoreNode(t, pool, gate.GlobalID(), cid.Runtime())
	created, err := store.Create(storeCtxOf(addStoreUser(t, pool), rbac.Superadmin), notificationrule.CreateInput{
		Name: "r", RuleType: "session.started", ChannelID: cid, MessageTemplate: "{{.Data.session_name}} {{.Data.status}}",
	})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	worker, err := workernotification.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	session := storeSession(t, pool, "train")
	if _, err := pool.Exec(t.Context(), `INSERT INTO transition_history (id, created_at, updated_at, target_type, target_id, category, from_state, to_state, actor_type, result)
		VALUES (gen_random_uuid(), now(), now(), 'session', $1, 'state', 'creating', 'running', 'worker', 'success')`, session); err != nil {
		t.Fatal(err)
	}
	added, err := worker.Collect(t.Context(), 2*time.Hour, []string{"webhook", "email"})
	if err != nil || added != 1 {
		t.Fatalf("Collect() = %d, %v, want 1", added, err)
	}
	due, err := worker.Due(t.Context(), 10)
	if err != nil || len(due) != 1 || due[0].RuleID != created.ID || due[0].Data["session_name"] != "train" {
		t.Fatalf("Due() = %+v, %v", due, err)
	}
}
