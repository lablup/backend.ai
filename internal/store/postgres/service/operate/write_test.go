package operate_test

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
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// fieldKind is the field kind of the field tests.
type fieldKind struct{}

func (fieldKind) FieldType() entity.Type { return "domain_note" }

type noteID = entity.FieldID[fieldKind]

func newNoteID() noteID { return entity.NewFieldID[fieldKind](uuid.Must(uuid.NewV7())) }

// writeShape runs a write operation of one shape whose gate needs the bit on the domain
// id (or, for a scope, on the scope of that id).
type writeShape struct {
	name string
	kind string
	run  func(h *harness, ctx context.Context, body operate.Body[string], id entity.DomainID) (string, error)
	// targets is what an entry of a succeeded run names.
	targets func(id entity.DomainID, v string) []entity.RuntimeID
	// readFirst is true for a shape that reads the owner before it decides the operation:
	// a user who cannot read the owner gets InvalidInput with no entry.
	readFirst bool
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
			run: func(h *harness, ctx context.Context, body operate.Body[string], id entity.DomainID) (string, error) {
				return operate.Single(ctx, h.env, operate.SingleCall[entity.DomainID, string]{Op: rbac.SingleOp{Operation: op()}, ID: id, Body: body})
			},
			targets: func(id entity.DomainID, _ string) []entity.RuntimeID { return []entity.RuntimeID{id.Runtime()} },
			grant:   own,
		},
		{
			name: "Global", kind: "global",
			run: func(h *harness, ctx context.Context, body operate.Body[string], _ entity.DomainID) (string, error) {
				return operate.Global(ctx, h.env, operate.GlobalCall[string]{
					Op:        rbac.GlobalOp{Operation: op()},
					TargetsOf: func(v string) []entity.RuntimeID { return []entity.RuntimeID{domainRuntime(v)} },
					Body:      body,
				})
			},
			targets: created,
			grant:   func(h *harness, _ entity.DomainID) { h.grants.governed[h.global] = rbac.PermissionUpdate },
		},
		{
			name: "AtomicBulk", kind: "bulk",
			run: func(h *harness, ctx context.Context, body operate.Body[string], id entity.DomainID) (string, error) {
				return operate.AtomicBulk(ctx, h.env, operate.AtomicBulkCall[entity.DomainID, string]{Op: rbac.BulkOp{Operation: op()}, IDs: []entity.DomainID{id}, Body: body})
			},
			targets: func(id entity.DomainID, _ string) []entity.RuntimeID { return []entity.RuntimeID{id.Runtime()} },
			grant:   own,
		},
		{
			name: "Scope", kind: "scope",
			run: func(h *harness, ctx context.Context, body operate.Body[string], id entity.DomainID) (string, error) {
				return operate.Scope(ctx, h.env, operate.ScopeCall[string]{
					Op:        rbac.ScopeOp{Operation: op()},
					Scopes:    []entity.RuntimeID{id.Runtime()},
					TargetsOf: func(v string) []entity.RuntimeID { return []entity.RuntimeID{domainRuntime(v)} },
					Body:      body,
				})
			},
			targets: created,
			grant:   func(h *harness, id entity.DomainID) { h.grants.governed[id.Runtime()] = rbac.PermissionUpdate },
		},
		{
			name: "Relation", kind: "relation",
			run: func(h *harness, ctx context.Context, body operate.Body[string], id entity.DomainID) (string, error) {
				return operate.Relation(ctx, h.env, operate.RelationCall[string]{
					Op:   rbac.RelationOp{Operation: op()},
					Pair: rbacstore.Pair{From: id.Runtime(), To: id.Runtime()},
					Body: body,
				})
			},
			targets: func(entity.DomainID, string) []entity.RuntimeID { return nil },
			grant:   own,
		},
		{
			name: "Field", kind: "single_entity",
			run: func(h *harness, ctx context.Context, body operate.Body[string], id entity.DomainID) (string, error) {
				return operate.Field(ctx, h.env, operate.FieldCall[noteID, string]{
					Op: rbac.SingleOp{Operation: op()},
					ID: newNoteID(),
					Owner: func(context.Context, pgx.Tx) (entity.RuntimeID, error) {
						return id.Runtime(), nil
					},
					Body: func(ctx context.Context, tx pgx.Tx, _ entity.RuntimeID) (string, error) { return body(ctx, tx) },
				})
			},
			targets:   func(id entity.DomainID, _ string) []entity.RuntimeID { return []entity.RuntimeID{id.Runtime()} },
			readFirst: true,
			grant:     own,
		},
	}
}

func TestWriteShapes(t *testing.T) {
	for _, shape := range writeShapes() {
		t.Run(shape.name+"/success", func(t *testing.T) {
			h, id := newHarness(t), newID()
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
			h, id := newHarness(t), newID()
			shape.grant(h, id)
			v := newV7String()
			if _, err := shape.run(h, ctxOf(rbac.User), write(v, false), id); err != nil {
				t.Fatal(err)
			}
			wantWrites(t, h, v)
			wantResults(t, h, audit.Succeeded)
		})
		t.Run(shape.name+"/gate refused", func(t *testing.T) {
			h, id := newHarness(t), newID()
			if shape.readFirst {
				_, err := shape.run(h, ctxOf(rbac.User), write("x", false), id)
				wantCode(t, err, "domain_read_bad-request")
				wantWrites(t, h)
				wantLogCount(t, h, 0)
				return
			}
			_, err := shape.run(h, ctxOf(rbac.User), write("x", false), id)
			wantCode(t, err, "domain_update_forbidden")
			wantWrites(t, h)
			wantResults(t, h, audit.Refused)
			rows := wantLogCount(t, h, max(1, len(h.rec.entries[0].Targets)))
			wantRow(t, rows[0], shape.kind, "denied")
			wantDescription(t, rows[0], "domain_update_forbidden")
		})
		t.Run(shape.name+"/the decision fails", func(t *testing.T) {
			h, id := newHarness(t), newID()
			h.grants.failWith = ErrBody
			_, err := shape.run(h, ctxOf(rbac.User), write("x", false), id)
			if !errors.Is(err, ErrBody) {
				t.Fatalf("got %v, want the error of the decision", err)
			}
			wantWrites(t, h)
			if shape.readFirst {
				wantLogCount(t, h, 0)
				return
			}
			wantResults(t, h, audit.Failed)
			wantRow(t, h.logs(t)[0], shape.kind, "error")
		})
		t.Run(shape.name+"/body fails", func(t *testing.T) {
			h, id := newHarness(t), newID()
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
		t.Run(shape.name+"/no principal", func(t *testing.T) {
			h, id := newHarness(t), newID()
			_, err := shape.run(h, requestOnly(), write("x", false), id)
			wantCode(t, err, "domain_update_unauthorized")
			wantWrites(t, h)
			wantResults(t, h)
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/no request id", func(t *testing.T) {
			h, id := newHarness(t), newID()
			ctx := rbac.WithPrincipal(context.Background(), rbac.Principal{UserID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin})
			_, err := shape.run(h, ctx, write("x", false), id)
			wantCode(t, err, "audit_create_internal")
			wantWrites(t, h)
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/audit write fails", func(t *testing.T) {
			h, id := newHarness(t), newID()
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

// requestOnly is the context of a request that carries no principal.
func requestOnly() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), testRequestID)
	return requestctx.WithClientIP(ctx, netip.MustParseAddr(testClientIP))
}
