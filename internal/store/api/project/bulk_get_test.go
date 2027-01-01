package projectstore_test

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
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// projectReads counts the statements that read the projects table.
type projectReads struct{ n atomic.Int64 }

func (c *projectReads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "FROM projects") {
		c.n.Add(1)
	}
	return ctx
}

func (*projectReads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestBulkGetReadsProjectsWithAFixedNumberOfStatements(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	var ids []entity.ProjectID
	for range 6 {
		ids = append(ids, entity.NewID[entity.ProjectKind](e.project(t, d)))
	}
	reads := &projectReads{}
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
	s, err := projectstore.New(projectstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(traced, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	count := func(list []entity.ProjectID) int64 {
		reads.n.Store(0)
		res, err := s.BulkGet(adminCtx(), list)
		if err != nil || len(res.Successes) != len(list) {
			t.Fatalf("BulkGet = %+v, %v", res, err)
		}
		return reads.n.Load()
	}
	two := count(ids[:2])
	if six := count(ids); two == 0 || six != two {
		t.Errorf("statements of 2 projects = %d, of 6 = %d", two, six)
	}
}

// Every item of BulkGet is what Get answers for it: the value, or the error.
func TestBulkGetOfProjectsAnswersAsGet(t *testing.T) {
	e := newRelationEnv(t)
	d, other := newDomain(t, e.pool), newDomain(t, e.pool)
	full, bare := e.project(t, d), e.project(t, d)
	if _, err := e.pool.Exec(t.Context(), `UPDATE projects SET description = 'text', integration_name = 'ext' WHERE id = $1`, full); err != nil {
		t.Fatal(err)
	}
	id := func(v uuid.UUID) entity.ProjectID { return entity.NewID[entity.ProjectKind](v) }
	ids := []entity.ProjectID{id(full), id(e.project(t, other)), id(uuid.Must(uuid.NewV7())), id(bare)}
	for name, ctx := range map[string]context.Context{"superadmin": adminCtx(), "domain reader": e.actor(t, d)} {
		t.Run(name, func(t *testing.T) {
			res, err := e.s.BulkGet(ctx, ids)
			if err != nil {
				t.Fatal(err)
			}
			var found []project.Project
			failed := map[entity.ProjectID]error{}
			for _, f := range res.Failed {
				failed[f.ID] = f.Err
			}
			for _, i := range ids {
				got, err := e.s.Get(ctx, i)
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
	if _, err := e.s.BulkGet(adminCtx(), []entity.ProjectID{id(full), id(full)}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an id twice = %v, want InvalidInput", err)
	}
}
