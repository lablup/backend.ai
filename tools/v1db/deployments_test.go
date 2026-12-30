package main

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

type dpFound struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	State        string  `json:"state"`
	ReplicaCount int     `json:"replica_count"`
	Revision     *string `json:"current_revision_id"`
}

func (d dpFound) line() string {
	revision := ""
	if d.Revision != nil {
		revision = *d.Revision
	}
	b, _ := json.Marshal([]any{d.Name, d.State, d.ReplicaCount, revision})
	return string(b)
}

// The search of v2 finds the deployments of an upgraded database with their names, replica counts
// and current revisions.
func TestDeploymentSearchOnAnUpgradedDatabase(t *testing.T) {
	t.Parallel()
	want := map[string]string{}
	for _, d := range v1Deployments() {
		if d.state == "" {
			continue
		}
		f := dpFound{Name: d.name, State: d.state, ReplicaCount: max(d.replicas, 0)}
		if current := d.serving(); current != "" && !d.terminated() {
			f.Revision = &current
		}
		want[d.id()] = f.line()
	}
	for _, kind := range []schemaKind{freshSchema, upgradedSchema} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			pool := migrated(t, kind)
			c, err := app.Options{
				ListenAddr:    "127.0.0.1:0",
				Postgres:      db.Options{URL: dbtest.URL(t, pool)},
				Authenticator: vfSuperadmin{id: entity.NewID[entity.UserKind](uuid.MustParse(dpOwner))},
			}.Complete()
			if err != nil {
				t.Fatal(err)
			}
			s, err := app.New(t.Context(), c)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Stop(context.Background()) })
			if err := s.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
				"http://"+s.Addr().String()+"/api/v2/deployments/search", strings.NewReader(`{"limit": 100}`))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				b, _ := io.ReadAll(resp.Body)
				t.Fatalf("status = %d: %s", resp.StatusCode, b)
			}
			var page struct {
				Items      []dpFound `json:"items"`
				TotalCount int       `json:"total_count"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, d := range page.Items {
				got[d.ID] = d.line()
			}
			if page.TotalCount != len(want) || !maps.Equal(got, want) {
				t.Errorf("total = %d, deployments =\n%v\nwant\n%v", page.TotalCount, got, want)
			}
		})
	}
}

// The upgrade makes access tokens of the JWTs it can, and deletes the ended deployments of a user that is gone, as many
// as docs/upgrade.md says.
func TestDeploymentsDeletedByTheUpgrade(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewEmpty(t)
	ddl, err := readSchema(schemaDir(), upgradedSchema)
	if err != nil {
		t.Fatal(err)
	}
	loadRows(t, pool, target{schema: upgradedSchema, ddl: ddl, areas: areas(), now: time.Now()})
	checkQuery(t, pool, "11", "SELECT count(*)::text FROM public.endpoint_tokens")
	checkQuery(t, pool, "17", "SELECT count(*)::text FROM public.endpoints")
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrate.UpFS(t.Context(), sqlDB, mustAfter0001(t)); err != nil {
		t.Fatal(err)
	}
	checkQuery(t, pool, "0", "SELECT count(*)::text FROM public.deployment_access_tokens")
	checkQuery(t, pool, "3", "SELECT count(*)::text FROM public.ingress_access_tokens WHERE expires_at IS NOT NULL")
	// Every JWT starts with the base64url of {"
	checkQuery(t, pool, "0", "SELECT count(*)::text FROM public.ingress_access_tokens a WHERE to_jsonb(a)::text LIKE '%eyJ%'")
	checkQuery(t, pool, "16", "SELECT count(*)::text FROM public.deployments")
}
