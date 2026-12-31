package auditlogstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	auditlogstore "github.com/lablup/backend.ai/internal/store/api/auditlog"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// The READ of a session, held by a role of the project that owns it, is what reads its records:
// by the session, and the scopes of one record.
func TestTheReadOfASessionReadsItsRecords(t *testing.T) {
	e := newEnv(t, 0)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	one := func(sql string, args ...any) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	node := func(id entity.RuntimeID) uuid.UUID {
		t.Helper()
		n := one(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, string(id.Type), id.UUID)
		exec(`INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false)`, n)
		exec(`INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`, n)
		return n
	}
	// The users table is outside the graph; the rows of role_user_relations name a user id only.
	exec(`ALTER TABLE role_user_relations DROP CONSTRAINT fk_role_user_relations_user_id_users`)
	project := entity.RuntimeID{Type: entity.ProjectKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	session := entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	exec(`INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false)`, node(project), node(session))
	record := e.insert(t, logRow{typ: session.Type, id: session.UUID})

	// as is the context of a new user with a role of the project that reads the subject type.
	as := func(subject entity.Type) context.Context {
		t.Helper()
		u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.User}
		role := one(`INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
			"role-"+uuid.Must(uuid.NewV7()).String(), string(project.Type), project.UUID)
		exec(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, string(subject), int16(rbac.PermissionRead))
		exec(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, u.ID.UUID(), role)
		return requestctx.WithActor(e.user, requestctx.UserActor(u, u))
	}
	reader, other := as(session.Type), as(entity.VFolderKind{}.Type())

	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := auditlogstore.New(auditlogstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(e.pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Positions: writepos.New(), Audit: clientipmaskingstoretest.Recorder(t)},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := entity.NewFieldID[entity.AuditLogKind](record)
	targets := []auditlog.Target{{Entity: &session}}

	res, err := store.ScopedSearch(reader, targets, auditlog.SearchInput{})
	if err != nil || res.Total != 1 {
		t.Fatalf("reader, search = %+v, %v", res, err)
	}
	if _, err := store.SearchScopes(reader, id, query.Page{}); err != nil {
		t.Fatalf("reader, scopes of the record: %v", err)
	}
	if _, err := store.ScopedSearch(other, targets, auditlog.SearchInput{}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("other, search: %v", err)
	}
	if _, err := store.SearchScopes(other, id, query.Page{}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("other, scopes of the record: %v", err)
	}
}
