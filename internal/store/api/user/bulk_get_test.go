package userstore_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// userReads counts the statements that read the users table.
type userReads struct{ n atomic.Int64 }

func (c *userReads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "FROM users") {
		c.n.Add(1)
	}
	return ctx
}

func (*userReads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// reader adds a user and gives it the READ of each user of readable, in the scope of that user.
func (e env) reader(t *testing.T, d entity.DomainID, readable ...entity.UserID) context.Context {
	t.Helper()
	actor := e.create(t, d).ID
	for _, u := range readable {
		var role uuid.UUID
		if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', 'user', $2) RETURNING id`,
			"r-"+suffix(), u.UUID()).Scan(&role); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'user', $2, true)`, role, int16(rbac.PermissionRead)); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, actor.UUID(), role); err != nil {
			t.Fatal(err)
		}
	}
	return actorCtx(actor, rbac.User)
}

func TestBulkGetReadsUsersWithAFixedNumberOfStatements(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	var ids []entity.UserID
	for range 6 {
		ids = append(ids, e.create(t, d).ID)
	}
	reads := &userReads{}
	cfg := e.pool.Config()
	dbtest.Trace(cfg, reads)
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	singletons, err := rbacstore.LoadSingletons(t.Context(), traced)
	if err != nil {
		t.Fatal(err)
	}
	s, err := userstore.New(userstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(traced, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
		Hasher:   userstore.PBKDF2Hasher{},
	})
	if err != nil {
		t.Fatal(err)
	}
	count := func(list []entity.UserID) int64 {
		reads.n.Store(0)
		res, err := s.BulkGet(e.admin, list)
		if err != nil || len(res.Successes) != len(list) {
			t.Fatalf("BulkGet = %+v, %v", res, err)
		}
		return reads.n.Load()
	}
	two := count(ids[:2])
	if six := count(ids); two == 0 || six != two {
		t.Errorf("statements of 2 users = %d, of 6 = %d", two, six)
	}
}

// Every item of BulkGet is what Get answers for it: the value, or the error.
func TestBulkGetOfUsersAnswersAsGet(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	full, hidden, bare := e.create(t, d).ID, e.create(t, d).ID, e.create(t, d).ID
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET password = 'hash', need_password_change = true, password_changed_at = now(),
		full_name = 'Full', description = 'text', integration_name = 'ext', allowed_client_ips = '{192.0.2.1}',
		totp_activated = true, totp_activated_at = now(), container_uid = 1000, container_main_gid = 1001 WHERE id = $1`, full.UUID()); err != nil {
		t.Fatal(err)
	}
	missing := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	ids := []entity.UserID{full, hidden, missing, bare}
	for name, ctx := range map[string]context.Context{"superadmin": e.admin, "reader of two users": e.reader(t, d, full, bare)} {
		t.Run(name, func(t *testing.T) {
			res, err := e.store.BulkGet(ctx, ids)
			if err != nil {
				t.Fatal(err)
			}
			var found []user.User
			failed := map[entity.UserID]error{}
			for _, f := range res.Failed {
				failed[f.ID] = f.Err
			}
			for _, i := range ids {
				got, err := e.store.Get(ctx, i)
				if err == nil {
					found = append(found, got)
					continue
				}
				var one, many *errcode.Error
				if !errors.As(err, &one) || !errors.As(failed[i], &many) || one.Kind != many.Kind {
					t.Errorf("error of %v = %v, Get = %v", i, failed[i], err)
				}
			}
			if !reflect.DeepEqual(res.Successes, found) || len(found)+len(failed) != len(ids) {
				t.Errorf("successes = %+v, Get = %+v, failed = %v", res.Successes, found, failed)
			}
		})
	}
	if _, err := e.store.BulkGet(e.admin, []entity.UserID{full, full}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an id twice = %v, want InvalidInput", err)
	}
}
