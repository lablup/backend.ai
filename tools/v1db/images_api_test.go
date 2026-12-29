package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// imageAPIAuth is the superadmin for the request with the header X-Admin and the reader otherwise.
type imageAPIAuth struct{ admin, reader entity.UserID }

func (a imageAPIAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	if r.Header.Get("X-Admin") != "" {
		return requestctx.ActorUser{ID: a.admin, Role: rbac.Superadmin}, nil
	}
	return requestctx.ActorUser{ID: a.reader, Role: rbac.User}, nil
}

// imageAPIDatabase is the imageAPIDatabase v1 database after the migrations.
func imageAPIDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.NewEmpty(t)
	args := []string{"-schema", string(upgradedSchema), "-database-url", dbtest.URL(t, pool), "-schema-dir", "schema"}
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

// The images of the upgraded database are read over the API of the assembled server.
func TestImageAPIReadsTheUpgradedImages(t *testing.T) {
	t.Parallel()
	pool := imageAPIDatabase(t)
	reader := entity.NewID[entity.UserKind](uuid.MustParse(registryReaderID))
	// v1 reads a global registry with no link. The role of the public scope is one of accounts
	// and permissions, so the test makes it.
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	seed.NewRole(t, pool, seed.Role{
		Scope: singletons.Public, Users: []entity.UserID{reader},
		Grants: []seed.Grant{{On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead}},
	})
	c, err := app.Options{
		ListenAddr: "127.0.0.1:0", Postgres: db.Options{URL: dbtest.URL(t, pool)},
		Authenticator: imageAPIAuth{admin: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), reader: reader},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	server, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Stop(t.Context()) })
	if err := server.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(server.Handler())
	t.Cleanup(web.Close)

	// search is the images of a response as "name architecture state", sorted.
	search := func(path, body string, admin bool, status int) []string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, web.URL+"/api"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if admin {
			req.Header.Set("X-Admin", "1")
		}
		resp, err := web.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var page struct {
			Items []struct {
				Name         string `json:"name"`
				Architecture string `json:"architecture"`
				State        string `json:"state"`
			} `json:"items"`
		}
		if resp.StatusCode != status {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("%s %s: status = %d, want %d, body %s", path, body, resp.StatusCode, status, b)
		}
		if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, i := range page.Items {
			out = append(out, i.Name+" "+i.Architecture+" "+i.State)
		}
		slices.Sort(out)
		return out
	}
	// wanted is the images the area wants in one of the registries, or in all, with one of the states.
	wanted := func(states []string, registries ...int) []string {
		var out []string
		for _, r := range imageArea().rows {
			if r.table != "images" {
				continue
			}
			v := r.want[0].values
			name, arch, state := v["name"].(string), v["architecture"].(string), v["state"].(string)
			inRegistry := len(registries) == 0 || slices.ContainsFunc(registries, func(n int) bool { return v["namespace_id"] == registryID(n) })
			if inRegistry && slices.Contains(states, state) {
				out = append(out, name+" "+arch+" "+state)
			}
		}
		slices.Sort(out)
		return out
	}
	check := func(step string, got, want []string) {
		t.Helper()
		if len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("%s:\ngot  %q\nwant %q", step, got, want)
		}
	}

	all := []string{"ready", "deleted", "purging"}
	check("search of every state", search("/v2/images/search", `{"limit":100,"filter":{"state":{"in":["ready","deleted","purging"]}}}`, true, http.StatusOK), wanted(all))
	check("search", search("/v2/images/search", `{"limit":100}`, true, http.StatusOK), wanted([]string{"ready"}))

	// The reader is in the other project: its own registry and the global one.
	scoped := func(status int, registries ...int) []string {
		t.Helper()
		ids := make([]string, len(registries))
		for i, n := range registries {
			ids[i] = `"` + registryID(n) + `"`
		}
		body := `{"limit":100,"scope":{"container_registry_namespace_ids":[` + strings.Join(ids, ",") + `]}}`
		return search("/v2/images/scoped/search", body, false, status)
	}
	check("own and global registries", scoped(http.StatusOK, 2, 4), wanted([]string{"ready"}, 2, 4))
	// A registry linked to the other project only is refused, alone or with a readable one.
	scoped(http.StatusForbidden, 1)
	scoped(http.StatusForbidden, 2, 1)
}
