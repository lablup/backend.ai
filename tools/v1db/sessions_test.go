package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	workerapp "github.com/lablup/backend.ai/internal/worker/app"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// TestMigrateStopsOnSessions adds to the data one value the migrations of the sessions and the
// resource groups stop on, and checks that the run names it. The statuses are all the ones of
// 26.10.3 that are not ended (data/session/types.py, data/kernel/types.py).
func TestMigrateStopsOnSessions(t *testing.T) {
	t.Parallel()
	cases := map[string]stopCase{}
	for _, status := range []string{
		"PENDING", "DEPRIORITIZING", "RESERVED", "SCHEDULED", "PREPARING", "PULLING", "PREPARED", "CREATING",
		"RUNNING", "RESTARTING", "RUNNING_DEGRADED", "PREEMPTED", "RESCHEDULING", "TERMINATING",
	} {
		cases["session "+status] = stopCase{
			sql:     []string{"UPDATE public.sessions SET status = '" + status + "' WHERE id = '" + sessionTestID(1) + "'"},
			version: 15, want: []string{"1 sessions are not finished", sessionTestID(1)},
		}
	}
	for _, status := range []string{
		"PENDING", "RESERVED", "SCHEDULED", "PREPARING", "BUILDING", "PULLING", "PREPARED", "CREATING",
		"RUNNING", "RESTARTING", "RESIZING", "SUSPENDED", "TERMINATING",
	} {
		cases["kernel "+status] = stopCase{
			sql:     []string{"UPDATE public.kernels SET status = '" + status + "' WHERE id = '" + kernelTestID(1) + "'"},
			version: 15, want: []string{"1 kernels are not finished"},
		}
	}
	group := func(set string) []string {
		return []string{"UPDATE public.scaling_groups SET " + set + " WHERE name = 's-fair'"}
	}
	cases["shared memory that is not a number"] = stopCase{
		sql:     []string{`UPDATE public.kernels SET resource_opts = '{"shmem": "1g"}' WHERE id = '` + kernelTestID(1) + "'"},
		version: 18, want: []string{kernelTestID(1), "1g"},
	}
	cases["negative batch timeout"] = stopCase{
		sql:     []string{"UPDATE public.sessions SET batch_timeout = -1 WHERE id = '" + sessionTestID(2) + "'"},
		version: 18, want: []string{sessionTestID(2), "-1"},
	}
	cases["slot type of no kind"] = stopCase{
		sql:     []string{"INSERT INTO public.resource_slot_types (slot_name, slot_type) VALUES ('made.up', 'ratio')"},
		version: 32, want: []string{"made.up", "ratio"},
	}
	cases["scheduler that is not registered"] = stopCase{
		sql: group("scheduler = 'made-up'"), version: 36, want: []string{"s-fair", "made-up"},
	}
	cases["agent selector that is not registered"] = stopCase{
		sql:     group(`scheduler_opts = '{"agent_selection_strategy": "made-up"}'`),
		version: 36, want: []string{"s-fair", "made-up"},
	}
	cases["fair share weight of 0"] = stopCase{
		sql: group(`fair_share_spec = '{"default_weight": "0"}'`), version: 36, want: []string{"s-fair", "greater than 0"},
	}
	cases["fair share weight of an unknown slot"] = stopCase{
		sql:     group(`fair_share_spec = '{"resource_weights": {"made.up": "1"}}'`),
		version: 36, want: []string{"s-fair", "made.up"},
	}
	preset := func(slots string) []string {
		return []string{"UPDATE public.resource_presets SET resource_slots = '" + slots + "' WHERE name = 's-preset'"}
	}
	cases["preset slot that is no slot type"] = stopCase{
		sql: preset(`{"made.up": "1"}`), version: 38, want: []string{"s-preset", "made.up"},
	}
	cases["preset slot of null"] = stopCase{
		sql: preset(`{"cpu": null}`), version: 38, want: []string{"s-preset", "null"},
	}
	checkStops(t, cases)
}

func TestSearchSessionsOfAnUpgradedDatabase(t *testing.T) {
	t.Parallel()
	for _, kind := range []schemaKind{freshSchema, upgradedSchema} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			loginURL := startManager(t, migrated(t, kind))
			jar, err := cookiejar.New(nil)
			if err != nil {
				t.Fatal(err)
			}
			client := &http.Client{Jar: jar}
			post := func(url, body string, out any) {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = resp.Body.Close() }()
				data, err := io.ReadAll(resp.Body)
				if err != nil {
					t.Fatal(err)
				}
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("POST %s: %d %s", url, resp.StatusCode, data)
				}
				if out != nil {
					if err := json.Unmarshal(data, out); err != nil {
						t.Fatal(err)
					}
				}
			}
			post(loginURL, `{"slug":"password","username":"s-superadmin@example.com","password":"`+testPassword+`"}`, nil)
			var out struct {
				Items []struct {
					ID    string `json:"id"`
					Name  string `json:"name"`
					Type  string `json:"session_type"`
					State string `json:"state"`
				} `json:"items"`
			}
			post(strings.Replace(loginURL, "auth/login", "sessions/search", 1), `{"limit":100}`, &out)
			got := map[string]string{}
			for _, s := range out.Items {
				got[s.ID] = s.Name + "|" + s.Type + "|" + s.State
			}
			want := testSessions()
			if len(got) != len(want) {
				t.Errorf("%d sessions, want %d", len(got), len(want))
			}
			for _, s := range want {
				sessionType, state := "interactive", "terminated"
				if s.kind != "" {
					sessionType = s.kind
				}
				if s.status == "CANCELLED" {
					state = "cancelled"
				}
				if line := s.name + "|" + sessionType + "|" + state; got[sessionTestID(s.n)] != line {
					t.Errorf("session %d = %q, want %q", s.n, got[sessionTestID(s.n)], line)
				}
			}
		})
	}
}

// TestHistoryCopyOfAnUpgradedDatabase starts the worker on the upgraded database and checks what
// its copy of the old histories made of historyRows.
func TestHistoryCopyOfAnUpgradedDatabase(t *testing.T) {
	t.Parallel()
	for _, kind := range []schemaKind{freshSchema, upgradedSchema} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			pool := migrated(t, kind)
			c, err := workerapp.Options{Postgres: db.Options{URL: dbtest.URL(t, pool)}}.Complete()
			if err != nil {
				t.Fatal(err)
			}
			w, err := workerapp.New(t.Context(), c)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = w.Stop(context.Background()) })
			if err := w.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			const done = `SELECT count(*) FROM public.transition_history_imports
WHERE source IN ('session_scheduling_history', 'kernel_scheduling_history') AND completed_at IS NOT NULL`
			deadline := time.After(time.Minute)
			tick := time.NewTicker(100 * time.Millisecond)
			defer tick.Stop()
			for n := 0; n < 2; {
				select {
				case <-deadline:
					t.Fatalf("%d sources copied, want 2", n)
				case <-tick.C:
				}
				if err := pool.QueryRow(t.Context(), done).Scan(&n); err != nil {
					t.Fatal(err)
				}
			}
			const rows = `SELECT string_agg(concat_ws(' ', right(id::text, 1), from_state, to_state, result), ', ' ORDER BY created_at, id)
FROM public.transition_history WHERE target_type = `
			checkQuery(t, pool, "1 pending preparing success, 2 preparing running success, 3 running terminated failure", rows+"'session'")
			checkQuery(t, pool, "7 pending preparing success, 8 running terminated success", rows+"'kernel'")
			checkQuery(t, pool, "kernel_scheduling_history:0, session_scheduling_history:2",
				`SELECT string_agg(source || ':' || skipped, ', ' ORDER BY source) FROM public.transition_history_imports`)
		})
	}
}
