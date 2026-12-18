//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// The helpers of the vfolder spec tests (vfolder-test-spec.ko.md): requests as one user, the
// users and projects of 0.2, and the reads of the database the spec checks.

// reply is the answer of a request.
type reply struct {
	status int
	body   map[string]any
	header http.Header
}

// code returns error_code of a problem body.
func (r reply) code() string {
	c, _ := r.body["error_code"].(string)
	return c
}

func (r reply) str(key string) string {
	v, _ := r.body[key].(string)
	return v
}

// do sends a request with the token and returns the reply. An empty token sends no
// Authorization header.
func (w *world) do(token, method, path, body string) reply {
	w.t.Helper()
	req, err := http.NewRequestWithContext(w.t.Context(), method, w.api+path, strings.NewReader(body))
	if err != nil {
		w.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	out := reply{status: resp.StatusCode, header: resp.Header}
	if len(raw) > 0 && raw[0] == '{' {
		if err := json.Unmarshal(raw, &out.body); err != nil {
			w.t.Fatalf("body %q is not JSON: %v", raw, err)
		}
	}
	return out
}

// expect sends the request of the route ("POST /vfolders") and fails the test unless the
// status is want.
func (w *world) expect(token, route, body string, want int) reply {
	w.t.Helper()
	method, path, _ := strings.Cut(route, " ")
	r := w.do(token, method, path, body)
	if r.status != want {
		w.t.Fatalf("%s %s as %s: %d, want %d: %v", method, path, token, r.status, want, r.body)
	}
	return r
}

// check reports a failure unless the status is want, and the code when it is not empty.
func (w *world) check(what string, r reply, want int, code string) {
	w.t.Helper()
	if r.status != want || (code != "" && r.code() != code) {
		w.t.Errorf("%s: %d %s, want %d %s: %v", what, r.status, r.code(), want, code, r.body)
	}
}

// gql sends a GraphQL request with the token and returns data and the first error code.
func (w *world) gql(token, query string, vars map[string]any) (map[string]any, string) {
	w.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		w.t.Fatal(err)
	}
	url := strings.TrimSuffix(w.api, "/v2") + "/admin/gql"
	req, err := http.NewRequestWithContext(w.t.Context(), http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		w.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Data   map[string]any `json:"data"`
		Errors []struct {
			Message    string         `json:"message"`
			Extensions map[string]any `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		w.t.Fatalf("gql answer: %v", err)
	}
	code := ""
	if len(out.Errors) > 0 {
		code, _ = out.Errors[0].Extensions["code"].(string)
		if code == "" {
			code = "message:" + out.Errors[0].Message
		}
	}
	return out.Data, code
}

// newUser creates a user of the domain in the projects and returns its id and its token.
func (w *world) newUser(name, role string, projects ...string) (string, string) {
	w.t.Helper()
	ids, err := json.Marshal(projects)
	if err != nil {
		w.t.Fatal(err)
	}
	if projects == nil {
		ids = []byte("[]")
	}
	body := fmt.Sprintf(`{"domain_id":%q,"username":%q,"email":%q,"password":"Passw0rd!x","role":%q,"project_ids":%s,"resource_policy_id":%q,"storage_policy_id":%q}`,
		w.domain, name, name+"@example.com", role, ids, w.policy, w.storagePolicy)
	id := idOf(w.t, w.expect("admin", "POST "+"/users", body, http.StatusCreated).body)
	roles := map[string]rbac.SystemRole{"superadmin": rbac.Superadmin, "monitor": rbac.Monitor, "user": rbac.User, "admin": rbac.User}
	token := "tok-" + name
	w.auth.addUser(token, requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.MustParse(id)), Role: roles[role]})
	return id, token
}

// newProject creates a project of the domain.
func (w *world) newProject(name string) string {
	w.t.Helper()
	return idOf(w.t, w.expect("admin", "POST "+"/projects", fmt.Sprintf(`{"domain_id":%q,"name":%q}`, w.domain, name), http.StatusCreated).body)
}

// personalProject returns the personal project of the user.
func (w *world) personalProject(user string) string {
	w.t.Helper()
	var id string
	if err := w.pool.QueryRow(w.t.Context(), `SELECT id::text FROM projects WHERE type = 'personal' AND creator_id = $1`, user).Scan(&id); err != nil {
		w.t.Fatalf("the personal project of %s: %v", user, err)
	}
	return id
}

// exec runs a statement on the database of the world.
func (w *world) sql(stmt string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(w.t.Context(), stmt, args...); err != nil {
		w.t.Fatalf("%s: %v", stmt, err)
	}
}

// count runs a count query.
func (w *world) count(query string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.pool.QueryRow(w.t.Context(), query, args...).Scan(&n); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
	return n
}

// startWorker starts the worker of a world made with noWorker, or again after stopWorker.
func (w *world) startWorker() {
	w.t.Helper()
	w.worker = startWorldWorker(w.t, w.pool, w.opts, w.storage)
}

// stopWorker stops the worker of the world.
func (w *world) stopWorker() {
	w.t.Helper()
	if w.worker == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(w.t.Context()), stopWithin)
	defer cancel()
	if err := w.worker.Stop(ctx); err != nil {
		w.t.Fatalf("stop the worker: %v", err)
	}
	w.worker = nil
}

// mk creates a vfolder as the token with the body fields and returns its id. It does not wait.
func (w *world) mk(token, fields string) string {
	w.t.Helper()
	return idOf(w.t, w.expect(token, "POST "+"/vfolders", "{"+fields+"}", http.StatusCreated).body)
}

// mkIn creates a vfolder of the name in the project on the volume of the world.
func (w *world) mkIn(token, name, project string) string {
	w.t.Helper()
	return w.mk(token, fmt.Sprintf(`"name":%q,"project_id":%q,"storage_volume_id":%q`, name, project, w.volume))
}

// waitVF waits until the vfolder has the state.
func (w *world) waitVF(id, state string) {
	w.t.Helper()
	var last reply
	waitUntil(w.t, "vfolder "+id+" to be "+state, 30*time.Second, func() bool {
		last = w.do("admin", http.MethodGet, "/vfolders/"+id, "")
		return last.str("state") == state
	})
}

// setState writes the state of the vfolder in the database, for a state the API does not make.
func (w *world) setState(id, state string) {
	w.t.Helper()
	w.sql(`UPDATE vfolders SET state = $2::text,
		deleted_at = CASE WHEN $2::text IN ('deleted', 'purging') THEN COALESCE(deleted_at, now()) END,
		desired_state = CASE WHEN $2::text = 'purging' THEN 'purged' END WHERE id = $1`, id, state)
}

// historyRow is a row of transition_history.
type historyRow struct {
	from, to, actor, code string
	attempts              int
}

// history returns the transitions of the target, the oldest first.
func (w *world) history(id string) []historyRow {
	w.t.Helper()
	rows, err := w.pool.Query(w.t.Context(), `SELECT COALESCE(from_state, ''), to_state, COALESCE(actor_type, ''), COALESCE(error_code, ''), attempts
		FROM transition_history WHERE target_id = $1 ORDER BY created_at, id`, id)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var out []historyRow
	for rows.Next() {
		var r historyRow
		if err := rows.Scan(&r.from, &r.to, &r.actor, &r.code, &r.attempts); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// audits returns the status of each audit row of the action on the entity, the oldest first.
func (w *world) audits(action, id string) []string {
	w.t.Helper()
	rows, err := w.pool.Query(w.t.Context(), `SELECT status FROM audit_logs WHERE action_name = $1 AND ($2 = '' OR entity_id::text = $2) ORDER BY created_at, id`, action, id)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// addVolume inserts a storage volume row and returns its id.
func (w *world) addVolume(name, state string) string {
	w.t.Helper()
	var id string
	if err := w.pool.QueryRow(w.t.Context(), `INSERT INTO storage_volumes (name, state, deleted_at) VALUES ($1, $2::text, CASE WHEN $2::text = 'deleted' THEN now() END) RETURNING id::text`, name, state).Scan(&id); err != nil {
		w.t.Fatal(err)
	}
	return id
}

// spec is the world of 0.2: the users U1, U2 (members of P1), U3, the monitor MON and the
// model-store project PM, which every user of the domain joins.
type spec struct {
	*world
	p1, pm             string
	u1, u2, u3, mon    string
	tu1, tu2, tu3, tmo string
	pp1, pp2           string
}

// newSpec makes the world of the spec. It uses the Storage Proxy of the environment when it is
// there, else the fake one, and a volume row either way.
func newSpec(t *testing.T, o worldOptions) *spec {
	t.Helper()
	o.rolePresets = true
	if os.Getenv(envProxyAPI) != "" {
		o.storage = true
	}
	w := newWorldWith(t, o)
	if w.volume == "" {
		w.volume = w.addVolume("local", "ready")
	}
	s := &spec{world: w}
	s.p1 = w.newProject("p1")
	s.pm = w.newProject("pm")
	w.sql(`UPDATE projects SET type = 'model-store' WHERE id = $1`, s.pm)
	s.u1, s.tu1 = w.newUser("u1", "user", s.p1)
	s.u2, s.tu2 = w.newUser("u2", "user", s.p1)
	s.u3, s.tu3 = w.newUser("u3", "user")
	s.mon, s.tmo = w.newUser("mon", "monitor")
	s.pp1, s.pp2 = w.personalProject(s.u1), w.personalProject(s.u2)
	return s
}
