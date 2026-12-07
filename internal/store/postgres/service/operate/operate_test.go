package operate_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

var ErrBody = errors.New("the body failed")
var ErrAudit = errors.New("the audit write failed")

// noReader is the PermissionReader of a user that holds no bit.
type noReader struct{}

func (noReader) Owned(context.Context, pgx.Tx, rbac.Principal, []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, nil
}

func (noReader) Governed(context.Context, pgx.Tx, rbac.Principal, rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, nil
}

// recorder keeps the entries it is given. failWith makes it fail.
type recorder struct {
	entries  []audit.Entry
	failWith error
}

func (r *recorder) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	if r.failWith != nil {
		return r.failWith
	}
	r.entries = append(r.entries, e)
	return nil
}

// harness is the environment of a test: a pool with the table probe, which the bodies
// write to, and the recorder.
type harness struct {
	pool *pgxpool.Pool
	rec  *recorder
	env  operate.Env
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	pool := dbtest.NewEmpty(t)
	if _, err := pool.Exec(t.Context(), `CREATE TABLE probe (v text PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	return &harness{pool: pool, rec: rec, env: operate.Env{Pool: pool, Gate: rbacstore.NewGate(noReader{}, entity.RuntimeID{}, pool), Audit: rec}}
}

// writes returns the values the bodies left in the table, sorted.
func (h *harness) writes(t *testing.T) []string {
	t.Helper()
	rows, err := h.pool.Query(t.Context(), `SELECT v FROM probe ORDER BY v`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// write is a body that writes v. It fails after the write when fail is true.
func write(v string, fail bool) operate.Body[string] {
	return func(ctx context.Context, tx pgx.Tx) (string, error) {
		if _, err := tx.Exec(ctx, `INSERT INTO probe (v) VALUES ($1)`, v); err != nil {
			return "", err
		}
		if fail {
			return "", ErrBody
		}
		return v, nil
	}
}

func ctxOf(role rbac.SystemRole) context.Context {
	return rbac.WithPrincipal(context.Background(), rbac.Principal{UserID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: role})
}

func newID() entity.DomainID { return entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())) }

func op() rbac.Operation {
	return rbac.Operation{EntityType: "domain", Permission: rbac.PermissionUpdate, ActionName: "update_domain", CodeOperation: errcode.Update}
}

func wantCode(t *testing.T, err error, want string) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != want {
		t.Fatalf("got %v, want the error code %s", err, want)
	}
}

func wantEntries(t *testing.T, h *harness, want ...audit.Result) {
	t.Helper()
	got := make([]audit.Result, len(h.rec.entries))
	for i, e := range h.rec.entries {
		got[i] = e.Result
	}
	if !slices.Equal(got, want) {
		t.Fatalf("audit results = %v, want %v", got, want)
	}
}

func wantWrites(t *testing.T, h *harness, want ...string) {
	t.Helper()
	if got := h.writes(t); !slices.Equal(got, want) {
		t.Fatalf("writes = %v, want %v", got, want)
	}
}

func wantTargets(t *testing.T, e audit.Entry, want ...entity.RuntimeID) {
	t.Helper()
	if !slices.Equal(e.Targets, want) {
		t.Fatalf("targets = %v, want %v", e.Targets, want)
	}
}

// single and global run a write operation by the shape the case names.
type writeShape struct {
	name string
	run  func(h *harness, ctx context.Context, body operate.Body[string], id entity.DomainID) (string, error)
	// targets is what a succeeded entry names.
	targets func(id entity.DomainID, v string) []entity.RuntimeID
}

func writeShapes() []writeShape {
	return []writeShape{
		{
			name: "Single",
			run: func(h *harness, ctx context.Context, body operate.Body[string], id entity.DomainID) (string, error) {
				return operate.Single(ctx, h.env, operate.SingleCall[entity.DomainID, string]{Op: rbac.SingleOp{Operation: op()}, ID: id, Body: body})
			},
			targets: func(id entity.DomainID, _ string) []entity.RuntimeID { return []entity.RuntimeID{id.Runtime()} },
		},
		{
			name: "Global",
			run: func(h *harness, ctx context.Context, body operate.Body[string], _ entity.DomainID) (string, error) {
				return operate.Global(ctx, h.env, operate.GlobalCall[string]{
					Op: rbac.GlobalOp{Operation: op()},
					TargetsOf: func(v string) []entity.RuntimeID {
						return []entity.RuntimeID{{Type: "domain", UUID: uuid.MustParse(v)}}
					},
					Body: body,
				})
			},
			targets: func(_ entity.DomainID, v string) []entity.RuntimeID {
				return []entity.RuntimeID{{Type: "domain", UUID: uuid.MustParse(v)}}
			},
		},
	}
}

func TestWriteShapes(t *testing.T) {
	for _, shape := range writeShapes() {
		t.Run(shape.name+"/success", func(t *testing.T) {
			h, id := newHarness(t), newID()
			v := uuid.Must(uuid.NewV7()).String()
			got, err := shape.run(h, ctxOf(rbac.Superadmin), write(v, false), id)
			if err != nil || got != v {
				t.Fatalf("got %q, %v", got, err)
			}
			wantWrites(t, h, v)
			wantEntries(t, h, audit.Succeeded)
			wantTargets(t, h.rec.entries[0], shape.targets(id, v)...)
		})
		t.Run(shape.name+"/gate refused", func(t *testing.T) {
			h, id := newHarness(t), newID()
			_, err := shape.run(h, ctxOf(rbac.User), write("x", false), id)
			wantCode(t, err, "domain_update_forbidden")
			wantWrites(t, h)
			wantEntries(t, h, audit.Refused)
		})
		t.Run(shape.name+"/body fails", func(t *testing.T) {
			h, id := newHarness(t), newID()
			_, err := shape.run(h, ctxOf(rbac.Superadmin), write("x", true), id)
			if !errors.Is(err, ErrBody) {
				t.Fatalf("got %v, want the body error", err)
			}
			wantWrites(t, h)
			wantEntries(t, h, audit.Failed)
			if shape.name == "Global" {
				wantTargets(t, h.rec.entries[0])
			}
		})
		t.Run(shape.name+"/no principal", func(t *testing.T) {
			h, id := newHarness(t), newID()
			_, err := shape.run(h, context.Background(), write("x", false), id)
			wantCode(t, err, "domain_update_unauthorized")
			wantWrites(t, h)
			wantEntries(t, h, audit.Refused)
		})
		t.Run(shape.name+"/audit write fails", func(t *testing.T) {
			h, id := newHarness(t), newID()
			h.rec.failWith = ErrAudit
			_, err := shape.run(h, ctxOf(rbac.Superadmin), write(uuid.Must(uuid.NewV7()).String(), false), id)
			if !errors.Is(err, ErrAudit) {
				t.Fatalf("got %v, want the audit error", err)
			}
			wantWrites(t, h)
		})
	}
}

type readShape struct {
	name string
	run  func(h *harness, ctx context.Context, body operate.Body[string]) (string, error)
}

func readShapes() []readShape {
	return []readShape{
		{"ReadSingle", func(h *harness, ctx context.Context, body operate.Body[string]) (string, error) {
			return operate.ReadSingle(ctx, h.env, operate.SingleCall[entity.DomainID, string]{Op: rbac.SingleOp{Operation: op()}, ID: newID(), Body: body})
		}},
		{"ReadGlobal", func(h *harness, ctx context.Context, body operate.Body[string]) (string, error) {
			return operate.ReadGlobal(ctx, h.env, rbac.GlobalOp{Operation: op()}, body)
		}},
	}
}

func TestReadShapes(t *testing.T) {
	for _, shape := range readShapes() {
		t.Run(shape.name+"/success", func(t *testing.T) {
			h := newHarness(t)
			got, err := shape.run(h, ctxOf(rbac.Superadmin), func(context.Context, pgx.Tx) (string, error) { return "v", nil })
			if err != nil || got != "v" {
				t.Fatalf("got %q, %v", got, err)
			}
			wantEntries(t, h)
		})
		t.Run(shape.name+"/gate refused", func(t *testing.T) {
			h := newHarness(t)
			called := false
			_, err := shape.run(h, ctxOf(rbac.User), func(context.Context, pgx.Tx) (string, error) { called = true; return "", nil })
			wantCode(t, err, "domain_update_forbidden")
			if called {
				t.Fatal("the body ran after a refusal")
			}
			wantEntries(t, h)
		})
		t.Run(shape.name+"/body fails", func(t *testing.T) {
			h := newHarness(t)
			_, err := shape.run(h, ctxOf(rbac.Superadmin), func(context.Context, pgx.Tx) (string, error) { return "", ErrBody })
			if !errors.Is(err, ErrBody) {
				t.Fatalf("got %v, want the body error", err)
			}
			wantEntries(t, h)
		})
		t.Run(shape.name+"/no principal", func(t *testing.T) {
			h := newHarness(t)
			_, err := shape.run(h, context.Background(), func(context.Context, pgx.Tx) (string, error) { return "", nil })
			wantCode(t, err, "domain_update_unauthorized")
			wantEntries(t, h)
		})
	}
}

// bulkRun runs a Bulk of ids. The body writes the id and fails for the ids in failing.
func bulkRun(ctx context.Context, h *harness, ids []entity.DomainID, failing ...entity.DomainID) (query.Partial[entity.DomainID, entity.DomainID], error) {
	return operate.Bulk(ctx, h.env, operate.BulkCall[entity.DomainID, entity.DomainID]{
		Op:  rbac.BulkOp{Operation: op()},
		IDs: ids,
		Apply: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (entity.DomainID, error) {
			if _, err := tx.Exec(ctx, `INSERT INTO probe (v) VALUES ($1)`, id.String()); err != nil {
				return id, err
			}
			if slices.Contains(failing, id) {
				return id, ErrBody
			}
			return id, nil
		},
	})
}

func idStrings(ids ...entity.DomainID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	slices.Sort(out)
	return out
}

func TestBulk(t *testing.T) {
	t.Run("success keeps the request order", func(t *testing.T) {
		h := newHarness(t)
		ids := []entity.DomainID{newID(), newID(), newID()}
		res, err := bulkRun(ctxOf(rbac.Superadmin), h, ids)
		if err != nil || !slices.Equal(res.Successes, ids) || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
		wantWrites(t, h, idStrings(ids...)...)
		wantEntries(t, h, audit.Succeeded, audit.Succeeded, audit.Succeeded)
		for i, id := range ids {
			wantTargets(t, h.rec.entries[i], id.Runtime())
		}
	})
	t.Run("a failed item is undone and the others stay", func(t *testing.T) {
		h := newHarness(t)
		ids := []entity.DomainID{newID(), newID(), newID()}
		res, err := bulkRun(ctxOf(rbac.Superadmin), h, ids, ids[1])
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Successes, []entity.DomainID{ids[0], ids[2]}) || len(res.Failed) != 1 || res.Failed[0].ID != ids[1] || !errors.Is(res.Failed[0].Err, ErrBody) {
			t.Fatalf("got %+v", res)
		}
		wantWrites(t, h, idStrings(ids[0], ids[2])...)
		wantEntries(t, h, audit.Succeeded, audit.Failed, audit.Succeeded)
		wantTargets(t, h.rec.entries[1], ids[1].Runtime())
	})
	t.Run("a denied item is a failure and runs no body", func(t *testing.T) {
		h := newHarness(t)
		ids := []entity.DomainID{newID(), newID()}
		res, err := bulkRun(ctxOf(rbac.User), h, ids)
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 2 {
			t.Fatalf("got %+v, %v", res, err)
		}
		for i, f := range res.Failed {
			if f.ID != ids[i] {
				t.Fatalf("failure %d is %s, want %s", i, f.ID, ids[i])
			}
			wantCode(t, f.Err, "domain_update_forbidden")
		}
		wantWrites(t, h)
		wantEntries(t, h, audit.Refused, audit.Refused)
		wantTargets(t, h.rec.entries[0], ids[0].Runtime())
	})
	t.Run("no principal fails the whole call", func(t *testing.T) {
		h := newHarness(t)
		res, err := bulkRun(context.Background(), h, []entity.DomainID{newID()})
		wantCode(t, err, "domain_update_unauthorized")
		if len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Fatalf("got %+v", res)
		}
		wantWrites(t, h)
		wantEntries(t, h)
	})
	t.Run("audit write fails", func(t *testing.T) {
		h := newHarness(t)
		h.rec.failWith = ErrAudit
		_, err := bulkRun(ctxOf(rbac.Superadmin), h, []entity.DomainID{newID()})
		if !errors.Is(err, ErrAudit) {
			t.Fatalf("got %v, want the audit error", err)
		}
		wantWrites(t, h)
	})
}
