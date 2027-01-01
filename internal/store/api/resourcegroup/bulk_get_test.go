package resourcegroupstore_test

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
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
)

// resourceGroupReads counts the statements that read the resource_groups table.
type resourceGroupReads struct{ n atomic.Int64 }

func (c *resourceGroupReads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "FROM resource_groups") {
		c.n.Add(1)
	}
	return ctx
}

func (*resourceGroupReads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestBulkGetReadsResourceGroupsWithAFixedNumberOfStatements(t *testing.T) {
	e := newEnv(t)
	var ids []entity.ResourceGroupID
	for _, name := range []string{"bulk-1", "bulk-2", "bulk-3", "bulk-4", "bulk-5", "bulk-6"} {
		ids = append(ids, e.create(t, name).ID)
	}
	reads := &resourceGroupReads{}
	cfg := e.pool.Config()
	dbtest.Trace(cfg, reads)
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	s := buildStore(t, traced, storeParts{singletons: singletons, audit: &recorder{}, wakeup: dropWake{}})
	count := func(list []entity.ResourceGroupID) int64 {
		reads.n.Store(0)
		res, err := s.BulkGet(e.admin, list)
		if err != nil || len(res.Successes) != len(list) {
			t.Fatalf("BulkGet = %+v, %v", res, err)
		}
		return reads.n.Load()
	}
	two := count(ids[:2])
	if six := count(ids); two == 0 || six != two {
		t.Errorf("statements of 2 resource groups = %d, of 6 = %d", two, six)
	}
}

// Every item of BulkGet is what Get answers for it: the value, or the error.
func TestBulkGetOfResourceGroupsAnswersAsGet(t *testing.T) {
	e := newEnv(t)
	cluster := e.addCluster(t, "bulk-cluster")
	created, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "bulk-full", ExecutionEnvironmentID: &cluster, NodeLabelValues: []string{"b", "a"}})
	if err != nil {
		t.Fatal(err)
	}
	full, hidden, bare := created.ID, e.create(t, "bulk-hidden").ID, e.create(t, "bulk-bare").ID
	if _, err := e.pool.Exec(t.Context(), `UPDATE resource_groups SET description = 'text', network_driver = 'overlay', allowed_session_types = '{interactive,batch}' WHERE id = $1`, full.UUID()); err != nil {
		t.Fatal(err)
	}
	p := e.addProject(t)
	e.linkProject(t, p, resourcegroup.ResourceGroup{ID: full})
	e.linkProject(t, p, resourcegroup.ResourceGroup{ID: bare})
	member := e.addUserID(t)
	reader := e.userWithRole(t, member.UUID(), roleGrant{ScopeType: entity.ProjectKind{}.Type(), ScopeID: p.UUID(), On: resourcegroup.Type(), Perm: rbac.PermissionRead})
	missing := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	ids := []entity.ResourceGroupID{full, hidden, missing, bare}
	for name, ctx := range map[string]context.Context{"superadmin": e.admin, "project reader": reader} {
		t.Run(name, func(t *testing.T) {
			res, err := e.store.BulkGet(ctx, ids)
			if err != nil {
				t.Fatal(err)
			}
			var found []resourcegroup.ResourceGroup
			failed := map[entity.ResourceGroupID]error{}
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
			if len(found) == 0 || !reflect.DeepEqual(res.Successes, found) || len(found)+len(failed) != len(ids) {
				t.Errorf("successes = %+v, Get = %+v, failed = %v", res.Successes, found, failed)
			}
		})
	}
	if _, err := e.store.BulkGet(e.admin, []entity.ResourceGroupID{full, full}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an id twice = %v, want InvalidInput", err)
	}
}
