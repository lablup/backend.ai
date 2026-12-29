package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// The upgrade tells how many rows and values of these cases it changes.
func TestTheNoticesOfThePresetUpgrade(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewEmpty(t)
	ddl, err := readSchema(schemaDir(), upgradedSchema)
	if err != nil {
		t.Fatal(err)
	}
	loadRows(t, pool, target{schema: upgradedSchema, ddl: ddl, areas: areas(), now: time.Now()})
	var mu sync.Mutex
	var notices []string
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) {
		mu.Lock()
		defer mu.Unlock()
		notices = append(notices, n.Message)
	}
	sqlDB := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrate.UpFS(t.Context(), sqlDB, mustAfter0001(t)); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, want := range []string{
		"deleted 1 deployment revision presets of an image that does not exist",
		"deleted 2 preset resource slots with a quantity of 0",
		"1 deployment revision presets repeated a resource option name, the last value stays",
		"1 model cards had a domain other than the one of their project, and take the one of the project",
		"1 deployments have a creator who is not a user, and keep no creator",
	} {
		if !slices.Contains(notices, want) {
			t.Errorf("no notice %q", want)
		}
	}
}

// startFrom posts body to url and returns the status and the answer.
func startFrom(t *testing.T, url string, body []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, answer
}

// A model deployment of v2 starts from each revision preset of an upgraded database and takes its
// strategy and settings.
func TestModelDeploymentsFromUpgradedRevisionPresets(t *testing.T) {
	t.Parallel()
	pool := migrated(t, upgradedSchema)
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
	url := "http://" + s.Addr().String() + "/api/v2/model-deployments"
	for _, p := range v1RevisionPresets() {
		// A preset of a deleted image starts nothing, and only pvVariant has a definition with a port.
		if p.gone() || p.variant != pvVariant || p.n == pvDeletedImgNo || p.otherOption {
			continue
		}
		name := "from-preset-" + strconv.Itoa(p.n)
		body, err := json.Marshal(values{
			"name": name, "project_id": dpProject, "resource_group_id": dpResourceID,
			"initial_revision": values{"revision_preset_id": p.id(), "model_mount_config": values{"vfolder_id": vfID(vfFolderKind, vfData)}},
		})
		if err != nil {
			t.Fatal(err)
		}
		status, answer := startFrom(t, url, body)
		if status != http.StatusCreated {
			t.Errorf("preset %d %s: status = %d: %s", p.n, p.name, status, answer)
			continue
		}
		strategy, settings := p.strategy()
		want, err := json.Marshal(settings)
		if err != nil {
			t.Fatal(err)
		}
		var found string
		var same bool
		if err := pool.QueryRow(t.Context(), `SELECT strategy, strategy_settings = $2::jsonb FROM deployments WHERE name = $1`,
			name, string(want)).Scan(&found, &same); err != nil {
			t.Fatal(err)
		}
		if found != strategy || !same {
			t.Errorf("preset %d %s: strategy %s, settings equal %t, want %s %s", p.n, p.name, found, same, strategy, want)
		}
	}
}
