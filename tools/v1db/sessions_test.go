package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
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
			version: 15, want: []string{"1 kernels are not finished", kernelTestID(1)},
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
	const ghost = "33500000-0000-7000-8099-000000000001"
	for _, field := range []string{"order", "mode", "victim_scope"} {
		cases["preemption "+field+" that is not registered"] = stopCase{
			sql:     group(`scheduler_opts = '{"preemption": {"` + field + `": "made-up"}}'`),
			version: 36, want: []string{"s-fair", "made-up"},
		}
	}
	cases["default kernel of an image that does not exist"] = stopCase{
		sql:     group(`default_session_options = '{"default_kernel_execution_spec": {"resource_input": {"image_id": "` + ghost + `"}}}'`),
		version: 36, want: []string{"s-fair", ghost},
	}
	cases["default kernel of a folder that does not exist"] = stopCase{
		sql:     group(`default_session_options = '{"default_kernel_execution_spec": {"mounts": [{"vfolder_id": "` + ghost + `"}]}}'`),
		version: 36, want: []string{"s-fair", ghost},
	}
	cases["fair share weight that is not a number"] = stopCase{
		sql: group(`fair_share_spec = '{"default_weight": "many"}'`), version: 36, want: []string{"s-fair", "many"},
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
			// The session cookie is Secure and the test server speaks http, so it is set by hand.
			var cookies []*http.Cookie
			post := func(url, body string, out any) {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				for _, c := range cookies {
					req.AddCookie(c)
				}
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = resp.Body.Close() }()
				cookies = append(cookies, resp.Cookies()...)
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
				if line := s.displayName() + "|" + sessionType + "|" + state; got[sessionTestID(s.n)] != line {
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
WHERE source IN ('session_scheduling_history', 'kernel_scheduling_history', 'deployment_history', 'route_history')
    AND completed_at IS NOT NULL`
			deadline := time.After(time.Minute)
			tick := time.NewTicker(100 * time.Millisecond)
			defer tick.Stop()
			for n := 0; n < 4; {
				select {
				case <-deadline:
					t.Fatalf("%d sources copied, want 4", n)
				case <-tick.C:
				}
				if err := pool.QueryRow(t.Context(), done).Scan(&n); err != nil {
					t.Fatal(err)
				}
			}
			// The times are compared with the ones of the old row, which the migrations keep.
			const rows = `SELECT string_agg(concat_ws(' ', right(h.id::text, 1), COALESCE(h.from_state, 'NULL'), h.to_state, h.result,
    h.phase, h.message, h.attempts, h.created_at = o.created_at, h.updated_at = o.updated_at), ', ' ORDER BY h.created_at, h.id)
FROM public.transition_history h JOIN public.`
			const on = ` o ON o.id = h.id WHERE h.target_type = `
			checkQuery(t, pool, "1 NULL pending success enqueue 메시지 1 1 t t, "+
				"2 preparing creating success start-sessions 메시지 2 2 t t, "+
				"3 terminating terminated failure terminate-sessions 메시지 3 3 t t, "+
				"9 pending cancelled success cancel 메시지 9 9 t t", rows+"session_scheduling_history"+on+"'session'")
			checkQuery(t, pool, "7 pending preparing success schedule-sessions 메시지 7 7 t t, "+
				"8 terminating terminated failure terminate-sessions 메시지 8 8 t t", rows+"kernel_scheduling_history"+on+"'kernel'")
			checkQuery(t, pool, "5 pending deploying success check-pending 메시지 21 1 t t, "+
				"6 deploying ready success deploying 메시지 22 1 t t, "+
				"7 terminating terminated success destroying 메시지 23 1 t t", rows+"deployment_history"+on+"'deployment'")
			checkQuery(t, pool, "f creating running success provisioning 메시지 31 1 t t, "+
				"0 creating terminated failure provisioning 메시지 32 1 t t, "+
				"1 not_checked healthy success health-check 메시지 33 1 t t", rows+"route_history"+on+"'replica'")
			checkQuery(t, pool, "failed_to_start", `SELECT string_agg(h.error_code, ',')
FROM public.transition_history h JOIN public.route_history o ON o.id = h.id WHERE h.target_type = 'replica'`)
			checkQuery(t, pool, "deployment_history:2, kernel_scheduling_history:0, route_history:2, session_scheduling_history:2",
				`SELECT string_agg(source || ':' || skipped, ', ' ORDER BY source) FROM public.transition_history_imports`)
		})
	}
}
