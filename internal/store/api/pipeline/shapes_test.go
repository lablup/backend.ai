package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func scopeRun(ctx context.Context, h *harness, scopes []entity.RuntimeID, targets ...entity.RuntimeID) (string, error) {
	return pipeline.Write(ctx, h.env, targetedWriter[string]{
		testWriter: testWriter[string]{req: rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: op()}, Scopes: scopes}, body: write("v", false)},
		targets:    func(string) []entity.RuntimeID { return targets },
	})
}

func TestScope(t *testing.T) {
	tdb := newTestDB(t)
	t.Run("a row for each affected entity, each with every scope", func(t *testing.T) {
		h := tdb.harness(t)
		s1, s2 := newID().Runtime(), newID().Runtime()
		e1, e2 := domainRuntime(newV7String()), domainRuntime(newV7String())
		if _, err := scopeRun(ctxOf(rbac.Superadmin), h, []entity.RuntimeID{s1, s2}, e1, e2); err != nil {
			t.Fatal(err)
		}
		wantScopes(t, h.rec.entries[0], s1, s2)
		rows := wantLogCount(t, h, 2)
		for _, row := range rows {
			wantRow(t, row, "scope", "success")
			wantScopeRows(t, row, scopeText("domain", s1.UUID), scopeText("domain", s2.UUID))
		}
	})
	t.Run("no affected entity is one row of the entity type of the operation", func(t *testing.T) {
		h := tdb.harness(t)
		s := newID().Runtime()
		if _, err := scopeRun(ctxOf(rbac.Superadmin), h, []entity.RuntimeID{s}); err != nil {
			t.Fatal(err)
		}
		row := wantLogCount(t, h, 1)[0]
		wantRow(t, row, "scope", "success")
		wantNoEntity(t, row, "domain")
		wantScopeRows(t, row, scopeText("domain", s.UUID))
	})
	t.Run("one scope without the bit refuses all", func(t *testing.T) {
		h := tdb.harness(t)
		s1, s2 := newID().Runtime(), newID().Runtime()
		h.grants.governed[s1] = rbac.PermissionUpdate
		_, err := scopeRun(ctxOf(rbac.User), h, []entity.RuntimeID{s1, s2})
		wantCode(t, err, "domain_update_forbidden")
		wantWrites(t, h)
		row := wantLogCount(t, h, 1)[0]
		wantRow(t, row, "scope", "denied")
		wantNoEntity(t, row, "domain")
		wantScopeRows(t, row, scopeText("domain", s1.UUID), scopeText("domain", s2.UUID))
	})
	t.Run("no scope is an input error with no entry", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := scopeRun(ctxOf(rbac.Superadmin), h, nil)
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("a failed run names no entity", func(t *testing.T) {
		h := tdb.harness(t)
		s := newID().Runtime()
		_, err := pipeline.Write(ctxOf(rbac.Superadmin), h.env, targetedWriter[string]{
			testWriter: testWriter[string]{req: rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: op()}, Scopes: []entity.RuntimeID{s}}, body: write("v", true)},
			targets:    func(string) []entity.RuntimeID { return []entity.RuntimeID{domainRuntime(newV7String())} },
		})
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v", err)
		}
		row := wantLogCount(t, h, 1)[0]
		wantRow(t, row, "scope", "error")
		wantNoEntity(t, row, "domain")
	})
}

func TestRelation(t *testing.T) {
	tdb := newTestDB(t)
	run := func(h *harness, ctx context.Context, from, to entity.RuntimeID) (string, error) {
		return pipeline.Write(ctx, h.env, testWriter[string]{
			req:  rbac.RelationRequirement{Op: rbac.RelationOp{Operation: op()}, Ends: []entity.RuntimeID{from, to}},
			body: write("v", false),
		})
	}
	t.Run("one row that names no entity and no type, with both ends as scopes", func(t *testing.T) {
		h := tdb.harness(t)
		from, to := newID().Runtime(), newID().Runtime()
		if _, err := run(h, ctxOf(rbac.Superadmin), from, to); err != nil {
			t.Fatal(err)
		}
		row := wantLogCount(t, h, 1)[0]
		wantRow(t, row, "relation", "success")
		wantNoEntity(t, row, "")
		wantScopeRows(t, row, scopeText("domain", from.UUID), scopeText("domain", to.UUID))
	})
	t.Run("the same end twice is one scope row", func(t *testing.T) {
		h := tdb.harness(t)
		end := newID().Runtime()
		if _, err := run(h, ctxOf(rbac.Superadmin), end, end); err != nil {
			t.Fatal(err)
		}
		wantScopeRows(t, wantLogCount(t, h, 1)[0], scopeText("domain", end.UUID))
	})
	t.Run("every end of three is a scope row, a repeated one once", func(t *testing.T) {
		h := tdb.harness(t)
		a, b, c := newID().Runtime(), newID().Runtime(), newID().Runtime()
		_, err := pipeline.Write(ctxOf(rbac.Superadmin), h.env, testWriter[string]{
			req:  rbac.RelationRequirement{Op: rbac.RelationOp{Operation: op()}, Ends: []entity.RuntimeID{a, b, c, b}},
			body: write("v", false),
		})
		if err != nil {
			t.Fatal(err)
		}
		wantScopeRows(t, wantLogCount(t, h, 1)[0], scopeText("domain", a.UUID), scopeText("domain", b.UUID), scopeText("domain", c.UUID))
	})
	t.Run("one end without the bit refuses all", func(t *testing.T) {
		h := tdb.harness(t)
		a, b, c := newID().Runtime(), newID().Runtime(), newID().Runtime()
		h.grants.owned[a] = rbac.PermissionUpdate
		h.grants.owned[b] = rbac.PermissionUpdate
		_, err := pipeline.Write(ctxOf(rbac.User), h.env, testWriter[string]{
			req:  rbac.RelationRequirement{Op: rbac.RelationOp{Operation: op()}, Ends: []entity.RuntimeID{a, b, c}},
			body: write("v", false),
		})
		wantCode(t, err, "domain_update_forbidden")
		wantWrites(t, h)
		wantRow(t, wantLogCount(t, h, 1)[0], "relation", "denied")
	})
	t.Run("no end is invalid input and leaves no row", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := pipeline.Write(ctxOf(rbac.Superadmin), h.env, testWriter[string]{
			req:  rbac.RelationRequirement{Op: rbac.RelationOp{Operation: op()}},
			body: write("v", false),
		})
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("both ends need the bit", func(t *testing.T) {
		h := tdb.harness(t)
		from, to := newID().Runtime(), newID().Runtime()
		h.grants.owned[from] = rbac.PermissionUpdate
		_, err := run(h, ctxOf(rbac.User), from, to)
		wantCode(t, err, "domain_update_forbidden")
		wantWrites(t, h)
		row := wantLogCount(t, h, 1)[0]
		wantRow(t, row, "relation", "denied")
		wantScopeRows(t, row, scopeText("domain", from.UUID), scopeText("domain", to.UUID))
	})
}

// positions reads the write positions that the recorder stores.
func (h *harness) positions(t *testing.T, user entity.UserID) (userLSN *string, permission string) {
	t.Helper()
	if err := h.pool.QueryRow(t.Context(), `SELECT lsn::text FROM permission_write_position`).Scan(&permission); err != nil {
		t.Fatal(err)
	}
	var lsn string
	err := h.pool.QueryRow(t.Context(), `SELECT lsn::text FROM user_write_positions WHERE user_id = $1`, user.UUID()).Scan(&lsn)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, permission
	case err != nil:
		t.Fatal(err)
	}
	return &lsn, permission
}

func (h *harness) newUser(t *testing.T, name string) entity.UserID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	err := h.pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err = h.pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

func TestWritePositions(t *testing.T) {
	tdb := newTestDB(t)
	changesGraph := func(ctx context.Context, tx pgx.Tx) (string, error) {
		link := graph.Link{Scope: newID().Runtime(), Entity: newID().Runtime()}
		return "", graph.New().Ungovern(ctx, tx, link)
	}
	t.Run("a write records the user position", func(t *testing.T) {
		h := tdb.harness(t)
		user := h.newUser(t, "alice")
		_, before := h.positions(t, user)
		_, err := pipeline.Write(ctxOfUser(rbac.Superadmin, user), h.env, testWriter[string]{
			req: singleReq(newID()), body: write("v", false),
		})
		if err != nil {
			t.Fatal(err)
		}
		got, permission := h.positions(t, user)
		if got == nil || *got == "0/0" {
			t.Fatalf("user position = %v", got)
		}
		if permission != before {
			t.Fatalf("permission position moved from %s to %s without a graph change", before, permission)
		}
	})
	t.Run("a write that changes the permission graph records the permission position", func(t *testing.T) {
		h := tdb.harness(t)
		user := h.newUser(t, "bob")
		_, before := h.positions(t, user)
		_, err := pipeline.Write(ctxOfUser(rbac.Superadmin, user), h.env, testWriter[string]{
			req: singleReq(newID()), body: changesGraph,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, permission := h.positions(t, user); permission == before {
			t.Fatalf("permission position stayed at %s", permission)
		}
	})
	t.Run("a graph change of a failed body does not count", func(t *testing.T) {
		h := tdb.harness(t)
		user := h.newUser(t, "carol")
		_, before := h.positions(t, user)
		_, err := pipeline.Write(ctxOfUser(rbac.Superadmin, user), h.env, testWriter[string]{
			req: singleReq(newID()),
			body: func(ctx context.Context, tx pgx.Tx) (string, error) {
				if _, err := changesGraph(ctx, tx); err != nil {
					return "", err
				}
				return "", ErrBody
			},
		})
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v", err)
		}
		if _, permission := h.positions(t, user); permission != before {
			t.Fatalf("permission position moved to %s", permission)
		}
	})
	t.Run("a failed audit write records nothing", func(t *testing.T) {
		h := tdb.harness(t)
		user := h.newUser(t, "dave")
		h.rec.failWith = ErrAudit
		_, err := pipeline.Write(ctxOfUser(rbac.Superadmin, user), h.env, testWriter[string]{
			req: singleReq(newID()), body: write("v", false),
		})
		if !errors.Is(err, ErrAudit) {
			t.Fatalf("got %v", err)
		}
		if got, _ := h.positions(t, user); got != nil {
			t.Fatalf("user position = %s", *got)
		}
	})
}

func TestTheEntriesOfARunShareTheActionIDAndTheActor(t *testing.T) {
	tdb := newTestDB(t)
	h := tdb.harness(t)
	ids := []entity.DomainID{newID(), newID()}
	if _, err := bulkRun(ctxOf(rbac.Superadmin), h, ids); err != nil {
		t.Fatal(err)
	}
	if len(h.rec.entries) != 2 {
		t.Fatalf("entries = %d", len(h.rec.entries))
	}
	first, second := h.rec.entries[0], h.rec.entries[1]
	if first.ActionID != second.ActionID || first.ActionID == uuid.Nil || first.ActionID.Version() != 7 {
		t.Fatalf("action ids = %s, %s", first.ActionID, second.ActionID)
	}
	if first.Requester != second.Requester || first.ActedAs != second.ActedAs || first.RequestID != testRequestID || first.Result != audit.Succeeded {
		t.Fatalf("entries = %+v, %+v", first, second)
	}
	other := tdb.harness(t)
	if _, err := bulkRun(ctxOf(rbac.Superadmin), other, ids); err != nil {
		t.Fatal(err)
	}
	if other.rec.entries[0].ActionID == first.ActionID {
		t.Fatal("two runs share an action id")
	}
}
