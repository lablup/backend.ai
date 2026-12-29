package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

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
		if p.gone() || p.variant != pvVariant || p.n == pvDeletedImgNo {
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
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		answer, err := io.ReadAll(resp.Body)
		if cerr := resp.Body.Close(); cerr != nil {
			t.Fatal(cerr)
		}
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusCreated {
			t.Errorf("preset %d %s: status = %d: %s", p.n, p.name, resp.StatusCode, answer)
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
