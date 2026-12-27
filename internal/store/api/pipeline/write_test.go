package pipeline_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// writeShape runs a write operation of one shape whose gate needs the bit on the domain
// id (or, for a scope, on the scope of that id).
type writeShape struct {
	name string
	kind string
	run  func(h *harness, ctx context.Context, body bodyFn[string], id entity.DomainID) (string, error)
	// targets is what an entry of a succeeded run names.
	targets func(id entity.DomainID, v string) []entity.RuntimeID
	// grant makes the user hold the bit the operation needs on the id.
	grant func(h *harness, id entity.DomainID)
}

func writeShapes() []writeShape {
	created := func(_ entity.DomainID, v string) []entity.RuntimeID { return []entity.RuntimeID{domainRuntime(v)} }
	own := func(h *harness, id entity.DomainID) {
		h.grants.owned[id.Runtime()] = rbac.PermissionRead | rbac.PermissionUpdate
	}
	return []writeShape{
		{
			name: "Single", kind: "single_entity",
			run: func(h *harness, ctx context.Context, body bodyFn[string], id entity.DomainID) (string, error) {
				return pipeline.Write(ctx, h.env, testWriter[string]{req: singleReq(id), body: body})
			},
			targets: func(id entity.DomainID, _ string) []entity.RuntimeID { return []entity.RuntimeID{id.Runtime()} },
			grant:   own,
		},
		{
			name: "Global", kind: "global",
			run: func(h *harness, ctx context.Context, body bodyFn[string], _ entity.DomainID) (string, error) {
				return pipeline.Write(ctx, h.env, targetedWriter[string]{
					testWriter: testWriter[string]{req: globalReq(), body: body},
					targets:    func(v string) []entity.RuntimeID { return []entity.RuntimeID{domainRuntime(v)} },
				})
			},
			targets: created,
			grant:   func(h *harness, _ entity.DomainID) { h.grants.governed[h.global] = rbac.PermissionUpdate },
		},
		{
			name: "Scope", kind: "scope",
			run: func(h *harness, ctx context.Context, body bodyFn[string], id entity.DomainID) (string, error) {
				return pipeline.Write(ctx, h.env, targetedWriter[string]{
					testWriter: testWriter[string]{req: rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: op()}, Scopes: []entity.RuntimeID{id.Runtime()}}, body: body},
					targets:    func(v string) []entity.RuntimeID { return []entity.RuntimeID{domainRuntime(v)} },
				})
			},
			targets: created,
			grant:   func(h *harness, id entity.DomainID) { h.grants.governed[id.Runtime()] = rbac.PermissionUpdate },
		},
		{
			name: "Relation", kind: "relation",
			run: func(h *harness, ctx context.Context, body bodyFn[string], id entity.DomainID) (string, error) {
				req := rbac.RelationRequirement{Op: rbac.RelationOp{Operation: op()}, Ends: []entity.RuntimeID{id.Runtime(), id.Runtime()}}
				return pipeline.Write(ctx, h.env, testWriter[string]{req: req, body: body})
			},
			targets: func(entity.DomainID, string) []entity.RuntimeID { return nil },
			grant:   own,
		},
	}
}

func TestWriteShapes(t *testing.T) {
	tdb := newTestDB(t)
	for _, shape := range writeShapes() {
		t.Run(shape.name+"/success", func(t *testing.T) {
			h, id := tdb.harness(t), newID()
			v := newV7String()
			got, err := shape.run(h, ctxOf(rbac.Superadmin), write(v, false), id)
			if err != nil || got != v {
				t.Fatalf("got %q, %v", got, err)
			}
			wantWrites(t, h, v)
			wantResults(t, h, audit.Succeeded)
			wantTargets(t, h.rec.entries[0], shape.targets(id, v)...)
			wantRow(t, wantLogCount(t, h, max(1, len(shape.targets(id, v))))[0], shape.kind, "success")
		})
		t.Run(shape.name+"/a user holding the bit", func(t *testing.T) {
			h, id := tdb.harness(t), newID()
			shape.grant(h, id)
			v := newV7String()
			if _, err := shape.run(h, ctxOf(rbac.User), write(v, false), id); err != nil {
				t.Fatal(err)
			}
			wantWrites(t, h, v)
			wantResults(t, h, audit.Succeeded)
		})
		t.Run(shape.name+"/gate refused", func(t *testing.T) {
			h, id := tdb.harness(t), newID()
			_, err := shape.run(h, ctxOf(rbac.User), write("x", false), id)
			wantCode(t, err, "domain_update_forbidden")
			wantWrites(t, h)
			wantResults(t, h, audit.Refused)
			rows := wantLogCount(t, h, max(1, len(h.rec.entries[0].Targets)))
			wantRow(t, rows[0], shape.kind, "denied")
			wantDescription(t, rows[0], "domain_update_forbidden")
		})
		t.Run(shape.name+"/the decision fails", func(t *testing.T) {
			h, id := tdb.harness(t), newID()
			h.grants.failWith = ErrBody
			_, err := shape.run(h, ctxOf(rbac.User), write("x", false), id)
			if !errors.Is(err, ErrBody) {
				t.Fatalf("got %v, want the error of the decision", err)
			}
			wantWrites(t, h)
			wantResults(t, h, audit.Failed)
			wantRow(t, h.logs(t)[0], shape.kind, "error")
		})
		t.Run(shape.name+"/body fails", func(t *testing.T) {
			h, id := tdb.harness(t), newID()
			_, err := shape.run(h, ctxOf(rbac.Superadmin), write("x", true), id)
			if !errors.Is(err, ErrBody) {
				t.Fatalf("got %v, want the body error", err)
			}
			wantWrites(t, h)
			wantResults(t, h, audit.Failed)
			rows := h.logs(t)
			wantRow(t, rows[0], shape.kind, "error")
			wantDescription(t, rows[0], "*errors.errorString")
		})
		t.Run(shape.name+"/no actor", func(t *testing.T) {
			h, id := tdb.harness(t), newID()
			_, err := shape.run(h, requestOnly(), write("x", false), id)
			wantCode(t, err, "domain_update_unauthorized")
			wantWrites(t, h)
			wantResults(t, h)
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/no request id", func(t *testing.T) {
			h, id := tdb.harness(t), newID()
			ctx := withUser(context.Background(), requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin})
			_, err := shape.run(h, ctx, write("x", false), id)
			wantCode(t, err, "audit_create_internal")
			wantWrites(t, h)
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/audit write fails", func(t *testing.T) {
			h, id := tdb.harness(t), newID()
			h.rec.failWith = ErrAudit
			_, err := shape.run(h, ctxOf(rbac.Superadmin), write(newV7String(), false), id)
			if !errors.Is(err, ErrAudit) {
				t.Fatalf("got %v, want the audit error", err)
			}
			wantWrites(t, h)
			wantLogCount(t, h, 0)
		})
	}
}

// requestOnly is the context of a request that carries no actor.
func requestOnly() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), testRequestID)
	return requestctx.WithClientIP(ctx, netip.MustParseAddr(testClientIP))
}

// An AuditTargeter that names the entity of the requirement adds it once.
func TestWriteAuditTargetsNameEachEntityOnce(t *testing.T) {
	h := newHarness(t)
	id, other := newID(), newID()
	_, err := pipeline.Write(ctxOf(rbac.Superadmin), h.env, targetedWriter[string]{
		testWriter: testWriter[string]{
			req:  singleReq(id),
			body: func(context.Context, pgx.Tx) (string, error) { return "", nil },
		},
		targets: func(string) []entity.RuntimeID {
			return []entity.RuntimeID{other.Runtime(), id.Runtime(), other.Runtime()}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantTargets(t, h.rec.entries[0], id.Runtime(), other.Runtime())
	wantLogCount(t, h, 2)
}

// The detail of an AuditDetailer is in the description of a success, a refusal and a failure.
func TestWriteAuditDetail(t *testing.T) {
	tdb := newTestDB(t)
	for name, tc := range map[string]struct {
		role     rbac.SystemRole
		failBody bool
		prefix   string
	}{
		"success": {role: rbac.Superadmin, prefix: "Success (kind/name)"},
		"refused": {role: rbac.User, prefix: "domain_update_forbidden (kind/name)"},
		"failed":  {role: rbac.Superadmin, failBody: true, prefix: "*errors.errorString (kind/name)"},
	} {
		t.Run(name, func(t *testing.T) {
			h := tdb.harness(t)
			req := rbac.GlobalRequirement{Op: rbac.GlobalOp{Operation: op()}}
			w := detailedWriter[string]{testWriter: testWriter[string]{req: req, body: write("x", tc.failBody)}, detail: "kind/name"}
			_, _ = pipeline.Write(ctxOf(tc.role), h.env, w)
			rows := h.logs(t)
			if len(rows) != 1 {
				t.Fatalf("rows = %d", len(rows))
			}
			wantDescription(t, rows[0], tc.prefix)
		})
	}
}

func TestAnOwnActorWriteRefusesARequestThatActsAsAnotherUser(t *testing.T) {
	h := newHarness(t)
	req := rbac.GlobalRequirement{Op: rbac.GlobalOp{Operation: op()}}
	w := ownWriter[string]{testWriter[string]{req: req, body: write("x", false)}}
	requester := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	actedAs := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))

	// The user acted as passes the gate, and the request is refused all the same.
	ctx := requestctx.WithRequestID(context.Background(), testRequestID)
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr(testClientIP))
	as := requestctx.ActorUser{ID: actedAs, Role: rbac.Superadmin}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(requestctx.ActorUser{ID: requester, Role: rbac.Superadmin}, as))
	_, err := pipeline.Write(ctx, h.env, w)
	wantCode(t, err, "domain_update_forbidden")
	if got := h.writes(t); len(got) != 0 {
		t.Errorf("the body ran: %v", got)
	}
	rows := h.logs(t)
	if len(rows) != 1 || rows[0].Status != "denied" || rows[0].ActionName != "update_domain" {
		t.Fatalf("rows = %+v, want one denied row of the operation", rows)
	}

	// The same user as requester and acted as passes.
	if _, err := pipeline.Write(ctxOf(rbac.Superadmin), h.env, w); err != nil {
		t.Fatalf("the user itself: %v", err)
	}
}
