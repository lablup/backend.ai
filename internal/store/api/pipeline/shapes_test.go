package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func scopeRun(ctx context.Context, h *harness, scopes []entity.RuntimeID, targets ...entity.RuntimeID) (string, error) {
	return pipeline.Scope(ctx, h.env, pipeline.ScopeCall[string]{
		Op:        rbac.ScopeOp{Operation: op()},
		Scopes:    scopes,
		TargetsOf: func(string) []entity.RuntimeID { return targets },
		Body:      write("v", false),
	})
}

func TestScope(t *testing.T) {
	t.Run("a row for each affected entity, each with every scope", func(t *testing.T) {
		h := newHarness(t)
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
		h := newHarness(t)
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
		h := newHarness(t)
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
		h := newHarness(t)
		_, err := scopeRun(ctxOf(rbac.Superadmin), h, nil)
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("a failed run names no entity", func(t *testing.T) {
		h := newHarness(t)
		s := newID().Runtime()
		_, err := pipeline.Scope(ctxOf(rbac.Superadmin), h.env, pipeline.ScopeCall[string]{
			Op:        rbac.ScopeOp{Operation: op()},
			Scopes:    []entity.RuntimeID{s},
			TargetsOf: func(string) []entity.RuntimeID { return []entity.RuntimeID{domainRuntime(newV7String())} },
			Body:      write("v", true),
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
	run := func(h *harness, ctx context.Context, from, to entity.RuntimeID) (string, error) {
		return pipeline.Relation(ctx, h.env, pipeline.RelationCall[string]{
			Op:   rbac.RelationOp{Operation: op()},
			Ends: []entity.RuntimeID{from, to},
			Body: write("v", false),
		})
	}
	t.Run("one row that names no entity and no type, with both ends as scopes", func(t *testing.T) {
		h := newHarness(t)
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
		h := newHarness(t)
		end := newID().Runtime()
		if _, err := run(h, ctxOf(rbac.Superadmin), end, end); err != nil {
			t.Fatal(err)
		}
		wantScopeRows(t, wantLogCount(t, h, 1)[0], scopeText("domain", end.UUID))
	})
	t.Run("every end of three is a scope row, a repeated one once", func(t *testing.T) {
		h := newHarness(t)
		a, b, c := newID().Runtime(), newID().Runtime(), newID().Runtime()
		_, err := pipeline.Relation(ctxOf(rbac.Superadmin), h.env, pipeline.RelationCall[string]{
			Op:   rbac.RelationOp{Operation: op()},
			Ends: []entity.RuntimeID{a, b, c, b},
			Body: write("v", false),
		})
		if err != nil {
			t.Fatal(err)
		}
		wantScopeRows(t, wantLogCount(t, h, 1)[0], scopeText("domain", a.UUID), scopeText("domain", b.UUID), scopeText("domain", c.UUID))
	})
	t.Run("one end without the bit refuses all", func(t *testing.T) {
		h := newHarness(t)
		a, b, c := newID().Runtime(), newID().Runtime(), newID().Runtime()
		h.grants.owned[a] = rbac.PermissionUpdate
		h.grants.owned[b] = rbac.PermissionUpdate
		_, err := pipeline.Relation(ctxOf(rbac.User), h.env, pipeline.RelationCall[string]{
			Op:   rbac.RelationOp{Operation: op()},
			Ends: []entity.RuntimeID{a, b, c},
			Body: write("v", false),
		})
		wantCode(t, err, "domain_update_forbidden")
		wantWrites(t, h)
		wantRow(t, wantLogCount(t, h, 1)[0], "relation", "denied")
	})
	t.Run("no end is invalid input and leaves no row", func(t *testing.T) {
		h := newHarness(t)
		_, err := pipeline.Relation(ctxOf(rbac.Superadmin), h.env, pipeline.RelationCall[string]{
			Op:   rbac.RelationOp{Operation: op()},
			Body: write("v", false),
		})
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("both ends need the bit", func(t *testing.T) {
		h := newHarness(t)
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

func fieldRun(ctx context.Context, h *harness, owner func() (entity.RuntimeID, error)) (string, error) {
	return pipeline.Field(ctx, h.env, pipeline.FieldCall[noteID, string]{
		Op: rbac.SingleOp{Operation: op()},
		ID: newNoteID(),
		Owner: func(context.Context, pgx.Tx) (entity.RuntimeID, error) {
			return owner()
		},
		Body: func(ctx context.Context, tx pgx.Tx, _ entity.RuntimeID) (string, error) {
			return write("v", false)(ctx, tx)
		},
	})
}

func TestField(t *testing.T) {
	t.Run("the row of the owner names the field in the description", func(t *testing.T) {
		h, owner := newHarness(t), newID()
		if _, err := fieldRun(ctxOf(rbac.Superadmin), h, func() (entity.RuntimeID, error) { return owner.Runtime(), nil }); err != nil {
			t.Fatal(err)
		}
		row := wantLogCount(t, h, 1)[0]
		wantRow(t, row, "single_entity", "success")
		wantEntity(t, row, "domain", owner.UUID())
		wantDescription(t, row, "Success (domain_note:")
	})
	t.Run("an owner that is readable and not updatable is a refusal on the owner", func(t *testing.T) {
		h, owner := newHarness(t), newID()
		h.grants.owned[owner.Runtime()] = rbac.PermissionRead
		_, err := fieldRun(ctxOf(rbac.User), h, func() (entity.RuntimeID, error) { return owner.Runtime(), nil })
		wantCode(t, err, "domain_update_forbidden")
		row := wantLogCount(t, h, 1)[0]
		wantRow(t, row, "single_entity", "denied")
		wantEntity(t, row, "domain", owner.UUID())
	})
	t.Run("a missing owner and an unreadable owner are the same error with no entry", func(t *testing.T) {
		h, owner := newHarness(t), newID()
		_, missing := fieldRun(ctxOf(rbac.User), h, func() (entity.RuntimeID, error) {
			return entity.RuntimeID{}, errcode.NewField("domain", "note", errcode.Update, errcode.NotFound)
		})
		_, unreadable := fieldRun(ctxOf(rbac.User), h, func() (entity.RuntimeID, error) { return owner.Runtime(), nil })
		wantCode(t, missing, "domain_read_bad-request")
		wantCode(t, unreadable, "domain_read_bad-request")
		if missing.Error() != unreadable.Error() {
			t.Fatalf("the answers differ: %q and %q", missing, unreadable)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("a superadmin gets the missing owner as not found", func(t *testing.T) {
		h := newHarness(t)
		_, err := fieldRun(ctxOf(rbac.Superadmin), h, func() (entity.RuntimeID, error) {
			return entity.RuntimeID{}, errcode.NewField("domain", "note", errcode.Update, errcode.NotFound)
		})
		wantCode(t, err, "domain-note_update_not-found")
		wantLogCount(t, h, 0)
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
	err = h.pool.QueryRow(ctx, `INSERT INTO users (username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled)
		VALUES ($1::text, $1::text||'@example.com', 'active', 'd-'||$1::text, $2, 'user', 'p-'||$1::text, false) RETURNING uuid`, name, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

func TestWritePositions(t *testing.T) {
	changesGraph := func(ctx context.Context, tx pgx.Tx) (string, error) {
		link := graph.Link{Scope: newID().Runtime(), Entity: newID().Runtime()}
		return "", graph.New().Ungovern(ctx, tx, link)
	}
	t.Run("a write records the user position", func(t *testing.T) {
		h := newHarness(t)
		user := h.newUser(t, "alice")
		_, before := h.positions(t, user)
		_, err := pipeline.Single(ctxOfUser(rbac.Superadmin, user), h.env, pipeline.SingleCall[entity.DomainID, string]{
			Op: rbac.SingleOp{Operation: op()}, ID: newID(), Body: write("v", false),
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
		h := newHarness(t)
		user := h.newUser(t, "bob")
		_, before := h.positions(t, user)
		_, err := pipeline.Single(ctxOfUser(rbac.Superadmin, user), h.env, pipeline.SingleCall[entity.DomainID, string]{
			Op: rbac.SingleOp{Operation: op()}, ID: newID(), Body: changesGraph,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, permission := h.positions(t, user); permission == before {
			t.Fatalf("permission position stayed at %s", permission)
		}
	})
	t.Run("a graph change of a failed body does not count", func(t *testing.T) {
		h := newHarness(t)
		user := h.newUser(t, "carol")
		_, before := h.positions(t, user)
		_, err := pipeline.Single(ctxOfUser(rbac.Superadmin, user), h.env, pipeline.SingleCall[entity.DomainID, string]{
			Op: rbac.SingleOp{Operation: op()}, ID: newID(),
			Body: func(ctx context.Context, tx pgx.Tx) (string, error) {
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
		h := newHarness(t)
		user := h.newUser(t, "dave")
		h.rec.failWith = ErrAudit
		_, err := pipeline.Single(ctxOfUser(rbac.Superadmin, user), h.env, pipeline.SingleCall[entity.DomainID, string]{
			Op: rbac.SingleOp{Operation: op()}, ID: newID(), Body: write("v", false),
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
	h := newHarness(t)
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
	if first.Actor != second.Actor || first.RequestID != testRequestID || first.Result != audit.Succeeded {
		t.Fatalf("entries = %+v, %+v", first, second)
	}
	other := newHarness(t)
	if _, err := bulkRun(ctxOf(rbac.Superadmin), other, ids); err != nil {
		t.Fatal(err)
	}
	if other.rec.entries[0].ActionID == first.ActionID {
		t.Fatal("two runs share an action id")
	}
}
