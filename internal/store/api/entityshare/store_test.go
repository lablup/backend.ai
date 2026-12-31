package entitysharestore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	entitysharestore "github.com/lablup/backend.ai/internal/store/api/entityshare"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	u := requestctx.ActorUser{ID: id, Role: role}
	ctx := requestctx.WithRequestID(context.Background(), "request-share")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func insertUser(t *testing.T, pool *pgxpool.Pool, name string) (entity.UserID, uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name)
	var id uuid.UUID
	err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id), domainID
}

// addNode adds the permission graph node of an entity, which owns and governs itself.
func addNode(t *testing.T, pool *pgxpool.Pool, id entity.RuntimeID) {
	t.Helper()
	var node uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`,
		string(id.Type), id.UUID).Scan(&node)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false)`, node)
	exec(t, pool, `INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`, node)
}

// role is the permission on an entity type that a role of a scope holds.
type role struct {
	scope entity.RuntimeID
	typ   entity.Type
	p     rbac.Permission
}

// grant gives the user a role of the scope that holds the permission on the entity type.
func grant(t *testing.T, pool *pgxpool.Pool, user entity.UserID, g role) {
	t.Helper()
	var roleID uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(g.scope.Type), g.scope.UUID).Scan(&roleID)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, roleID, string(g.typ), int16(g.p))
	exec(t, pool, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), roleID)
}

// fixture is a vfolder in a project, a sharer and a recipient with a personal project.
type fixture struct {
	pool      *pgxpool.Pool
	store     *entitysharestore.Store
	gate      *rbacstore.Gate
	vfolder   entity.RuntimeID
	sharer    entity.UserID
	recipient entity.UserID
	other     entity.UserID
	personal  entity.RuntimeID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	store, err := entitysharestore.New(entitysharestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{pool: pool, store: store, gate: gate}
	var domainID uuid.UUID
	f.sharer, domainID = insertUser(t, pool, "es-sharer")
	f.recipient, _ = insertUser(t, pool, "es-recipient")
	f.other, _ = insertUser(t, pool, "es-other")
	for _, u := range []entity.UserID{f.sharer, f.recipient, f.other} {
		addNode(t, pool, u.Runtime())
	}
	exec(t, pool, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('es-pp', 0, 0, 0)`)
	var personal, project uuid.UUID
	err = pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, creator_id, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'es-personal', 'personal', $2, 'ready', '{}', '{}', 'es-pp') RETURNING id`, domainID, f.recipient.UUID()).Scan(&personal)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'es-project', 'general', 'ready', '{}', '{}', 'es-pp') RETURNING id`, domainID).Scan(&project)
	if err != nil {
		t.Fatal(err)
	}
	var vfolder uuid.UUID
	err = pool.QueryRow(t.Context(), `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('es-folder', $1, '/mnt/es', 'user:x', 'general', false, 'rw', 'ready') RETURNING id`, project).Scan(&vfolder)
	if err != nil {
		t.Fatal(err)
	}
	f.personal = entity.RuntimeID{Type: entity.ProjectKind{}.Type(), UUID: personal}
	f.vfolder = entity.RuntimeID{Type: "vfolder", UUID: vfolder}
	addNode(t, pool, f.personal)
	addNode(t, pool, f.vfolder)
	// The recipient answers shares of its own scope and reads what its personal project holds.
	grant(t, pool, f.recipient, role{f.recipient.Runtime(), entityshare.Type(), rbac.PermissionUpdate})
	grant(t, pool, f.recipient, role{f.personal, f.vfolder.Type, rbac.PermissionRead})
	grant(t, pool, f.recipient, role{f.recipient.Runtime(), entity.UserKind{}.Type(), rbac.PermissionRead})
	return f
}

func (f *fixture) offer(t *testing.T, cap *rbac.Permission) entityshare.EntityShare {
	t.Helper()
	got, err := f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: f.vfolder, Recipient: entityshare.Recipient{User: &f.recipient}, Cap: cap,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return got
}

// canRead decides the READ of the vfolder for the user at the permission graph.
func (f *fixture) canRead(t *testing.T, user entity.UserID) bool {
	t.Helper()
	tx, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	op := rbac.SingleOp{Operation: rbac.Operation{EntityType: f.vfolder.Type, Permission: rbac.PermissionRead, ActionName: "read_vfolder", CodeOperation: errcode.Read}}
	err = f.gate.Single(actorCtx(user, rbac.User), tx, op, f.vfolder)
	if err != nil && !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("Single: %v", err)
	}
	return err == nil
}

func TestAcceptedShareLetsTheRecipientReadAndRevokeTakesItBack(t *testing.T) {
	f := newFixture(t)
	share := f.offer(t, nil)
	if share.Status != entityshare.StatusPending || share.Recipient == nil || share.Recipient.UUID != f.recipient.UUID() {
		t.Fatalf("offer = %+v, want pending to the recipient", share)
	}
	if f.canRead(t, f.recipient) {
		t.Fatal("the recipient reads the vfolder before it accepts")
	}
	got, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID)
	if err != nil || got.Status != entityshare.StatusAccepted || got.ExpiresAt != nil {
		t.Fatalf("Accept = %+v, %v", got, err)
	}
	if !f.canRead(t, f.recipient) {
		t.Fatal("the recipient cannot read the vfolder after it accepts")
	}
	got, err = f.store.Revoke(actorCtx(f.sharer, rbac.Superadmin), share.ID)
	if err != nil || got.Status != entityshare.StatusRevoked {
		t.Fatalf("Revoke = %+v, %v", got, err)
	}
	if f.canRead(t, f.recipient) {
		t.Fatal("the recipient still reads the vfolder after the revoke")
	}
}

func TestCapLimitsWhatTheAcceptedShareAllows(t *testing.T) {
	f := newFixture(t)
	update := rbac.PermissionUpdate
	share := f.offer(t, &update)
	if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID); err != nil {
		t.Fatal(err)
	}
	if f.canRead(t, f.recipient) {
		t.Fatal("a share capped to UPDATE lets the recipient read")
	}
}

func TestLeaveGivesTheShareBack(t *testing.T) {
	f := newFixture(t)
	share := f.offer(t, nil)
	rc := actorCtx(f.recipient, rbac.User)
	if _, err := f.store.Accept(rc, share.ID); err != nil {
		t.Fatal(err)
	}
	got, err := f.store.Leave(rc, share.ID)
	if err != nil || got.Status != entityshare.StatusRevoked || f.canRead(t, f.recipient) {
		t.Fatalf("Leave = %+v, %v; want revoked and no read", got, err)
	}
}

func TestAnotherUserCannotAnswerTheShare(t *testing.T) {
	f := newFixture(t)
	share := f.offer(t, nil)
	if _, err := f.store.Accept(actorCtx(f.other, rbac.User), share.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Accept by another user: %v, want NotFound", err)
	}
}

func TestOfferAgainReplacesThePendingOffer(t *testing.T) {
	f := newFixture(t)
	first := f.offer(t, nil)
	read := rbac.PermissionRead
	second := f.offer(t, &read)
	if second.ID != first.ID || second.Cap == nil || *second.Cap != read {
		t.Fatalf("second offer = %+v, want the same share with the new cap", second)
	}
}

func TestAnswersOfTheWrongStatusAreConflicts(t *testing.T) {
	f := newFixture(t)
	share := f.offer(t, nil)
	rc := actorCtx(f.recipient, rbac.User)
	if _, err := f.store.Leave(rc, share.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Leave of a pending share: %v, want Conflict", err)
	}
	if _, err := f.store.Reject(rc, share.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Accept(rc, share.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Accept of a rejected share: %v, want Conflict", err)
	}
	if _, err := f.store.Revoke(actorCtx(f.sharer, rbac.Superadmin), share.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Revoke of a rejected share: %v, want Conflict", err)
	}
}

func TestCancelEndsAPendingOffer(t *testing.T) {
	f := newFixture(t)
	share := f.offer(t, nil)
	got, err := f.store.Cancel(actorCtx(f.sharer, rbac.Superadmin), share.ID)
	if err != nil || got.Status != entityshare.StatusCanceled {
		t.Fatalf("Cancel = %+v, %v", got, err)
	}
}

func TestMySearchFindsTheSharesOfTheSharerAndTheRecipient(t *testing.T) {
	f := newFixture(t)
	f.offer(t, nil)
	res, err := f.store.MySearch(actorCtx(f.recipient, rbac.User), entityshare.MySearchInput{Sides: []entityshare.Side{entityshare.SideRecipient}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("recipient MySearch = %+v, %v; want the offer", res, err)
	}
	res, err = f.store.MySearch(actorCtx(f.sharer, rbac.Superadmin), entityshare.MySearchInput{Sides: []entityshare.Side{entityshare.SideSharer}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("sharer MySearch = %+v, %v; want the offer", res, err)
	}
}

func TestTargetNameIsSetWithoutTheReadOfTheTarget(t *testing.T) {
	f := newFixture(t)
	created := f.offer(t, nil)
	if created.TargetName == nil || *created.TargetName != "es-folder" {
		t.Fatalf("Create TargetName = %v, want es-folder", created.TargetName)
	}
	if f.canRead(t, f.recipient) {
		t.Fatal("the recipient reads the vfolder before it accepts")
	}
	res, err := f.store.MySearch(actorCtx(f.recipient, rbac.User), entityshare.MySearchInput{Sides: []entityshare.Side{entityshare.SideRecipient}})
	if err != nil || len(res.Items) != 1 || res.Items[0].TargetName == nil || *res.Items[0].TargetName != "es-folder" {
		t.Fatalf("recipient MySearch = %+v, %v; want the name es-folder", res, err)
	}
	res, err = f.store.MySearch(actorCtx(f.sharer, rbac.Superadmin), entityshare.MySearchInput{Sides: []entityshare.Side{entityshare.SideSharer}})
	if err != nil || len(res.Items) != 1 || res.Items[0].TargetName == nil || *res.Items[0].TargetName != "es-folder" {
		t.Fatalf("sharer MySearch = %+v, %v; want the name es-folder", res, err)
	}
	got, err := f.store.Get(actorCtx(f.sharer, rbac.Superadmin), created.ID)
	if err != nil || got.TargetName == nil || *got.TargetName != "es-folder" {
		t.Fatalf("Get = %+v, %v; want the name es-folder", got, err)
	}
	got, err = f.store.Accept(actorCtx(f.recipient, rbac.User), created.ID)
	if err != nil || got.TargetName == nil || *got.TargetName != "es-folder" {
		t.Fatalf("Accept = %+v, %v; want the name es-folder", got, err)
	}
}

func TestTargetNameIsNilForADeletedTarget(t *testing.T) {
	f := newFixture(t)
	f.offer(t, nil)
	exec(t, f.pool, `UPDATE vfolders SET state = 'deleted', deleted_at = now() WHERE id = $1`, f.vfolder.UUID)
	res, err := f.store.MySearch(actorCtx(f.sharer, rbac.Superadmin), entityshare.MySearchInput{Sides: []entityshare.Side{entityshare.SideSharer}})
	if err != nil || len(res.Items) != 1 || res.Items[0].TargetName != nil {
		t.Fatalf("MySearch = %+v, %v; want a nil name", res, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	f := newFixture(t)
	spec, orders := entitysharestore.SpecOf(f.store)
	searchtest.CheckOrderIndexes(t, f.pool, spec, orders)
}

func TestOfferAgainToAnAcceptedRecipientThatOwnsTheTargetLeavesTheGraph(t *testing.T) {
	f := newFixture(t)
	share := f.offer(t, nil)
	if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID); err != nil {
		t.Fatal(err)
	}
	// The personal project comes to own the vfolder: the own edge must stay uncapped.
	exec(t, f.pool, `UPDATE entity_memberships SET capped = false WHERE member_entity_id = (SELECT id FROM virtual_entities WHERE entity_id = $1)
		AND virtual_entity_id = (SELECT id FROM virtual_entities WHERE entity_id = $2)`, f.vfolder.UUID, f.personal.UUID)
	read := rbac.PermissionRead
	if _, err := f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: f.vfolder, Recipient: entityshare.Recipient{User: &f.recipient}, Cap: &read,
	}); err != nil {
		t.Fatal(err)
	}
	var capped bool
	err := f.pool.QueryRow(t.Context(), `SELECT capped FROM entity_memberships
		WHERE member_entity_id = (SELECT id FROM virtual_entities WHERE entity_id = $1)
		AND virtual_entity_id = (SELECT id FROM virtual_entities WHERE entity_id = $2)`, f.vfolder.UUID, f.personal.UUID).Scan(&capped)
	if err != nil || capped {
		t.Fatalf("capped = %v, %v; want the own edge left as it is", capped, err)
	}
}
