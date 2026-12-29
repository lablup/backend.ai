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
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// vfSuperadmin authenticates every request as the superadmin of the data.
type vfSuperadmin struct{ id entity.UserID }

func (a vfSuperadmin) Authenticate(*http.Request) (requestctx.ActorUser, error) {
	return requestctx.ActorUser{ID: a.id, Role: rbac.Superadmin}, nil
}

// vfMigrated is a v1 database of kind with the rows of the areas, after the migrations.
func vfMigrated(t *testing.T, kind schemaKind) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.NewEmpty(t)
	args := []string{"-schema", string(kind), "-database-url", dbtest.URL(t, pool), "-schema-dir", "schema"}
	if err := run(t.Context(), args, io.Discard, time.Now()); err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrate.UpFS(t.Context(), sqlDB, after0001(t)); err != nil {
		t.Fatal(err)
	}
	return pool
}

// vfSearchURL runs the assembly of the Manager on the database of pool and returns the URL of the
// vfolder search.
func vfSearchURL(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	c, err := app.Options{
		ListenAddr:    "127.0.0.1:0",
		Postgres:      db.Options{URL: dbtest.URL(t, pool)},
		Authenticator: vfSuperadmin{id: entity.NewID[entity.UserKind](uuid.MustParse(vfAdmin))},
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
	return "http://" + s.Addr().String() + "/api/v2/vfolders/search"
}

type vfFound struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	State        string  `json:"state"`
	DesiredState *string `json:"desired_state"`
	ProjectID    string  `json:"project_id"`
}

// The search of v2 finds the folders of an upgraded database with their names and states.
func TestVFolderSearchOnAnUpgradedDatabase(t *testing.T) {
	t.Parallel()
	want := map[string]string{}
	for _, f := range v1Folders() {
		if f.state == "" {
			continue
		}
		desired := ""
		if f.state == "purging" {
			desired = "purged"
		}
		want[f.id()] = strings.Join([]string{f.name, f.state, desired, f.owner.project}, " ")
	}
	const body = `{"limit": 100, "filter": {"state": {"in": ["creating", "ready", "failed", "deleted", "purging"]}}}`
	for _, kind := range []schemaKind{freshSchema, upgradedSchema} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			url := vfSearchURL(t, vfMigrated(t, kind))
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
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
				Items      []vfFound `json:"items"`
				TotalCount int       `json:"total_count"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, v := range page.Items {
				desired := ""
				if v.DesiredState != nil {
					desired = *v.DesiredState
				}
				got[v.ID] = strings.Join([]string{v.Name, v.State, desired, v.ProjectID}, " ")
			}
			if page.TotalCount != len(want) || !maps.Equal(got, want) {
				t.Errorf("total = %d, vfolders =\n%v\nwant\n%v", page.TotalCount, got, want)
			}
		})
	}
}
