//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Chapters 6 to 10 of vfolder-test-spec.ko.md: the worker, mount policies, partial bulk, the
// common contract and auto mounts. The [package] items of chapter 6 are the tests of
// internal/worker/machines/vfolder.

func TestSpecWorker(t *testing.T) {
	s := newSpec(t, worldOptions{runtime: fakeRuntime})
	// W1
	a := s.mkIn(s.tu1, "w1", s.p1)
	s.waitVF(a, "ready")
	if h := s.history(a); len(h) != 2 || h[0].to != "creating" || h[1].from != "creating" || h[1].to != "ready" || h[1].actor != "worker" {
		t.Errorf("W1 history = %+v, want creating then creating -> ready by the worker", h)
	}
	// X4: an update leaves no history row.
	s.expect(s.tu1, "PATCH "+"/vfolders/"+a, `{"name":"w1x"}`, http.StatusOK)
	if n := len(s.history(a)); n != 2 {
		t.Errorf("X4 history rows after a rename = %d, want 2", n)
	}
	// W5, W6
	s.expect(s.tu1, "POST "+"/vfolders/"+a+"/delete", "", http.StatusOK)
	s.expect(s.tu1, "POST "+"/vfolders/"+a+"/purge", `{}`, http.StatusAccepted)
	waitUntil(t, "W6 the purged row to go", waitFor, func() bool { return s.do("admin", http.MethodGet, "/vfolders/"+a, "").status == http.StatusNotFound })
	h := s.history(a)
	var states []string
	for _, r := range h {
		states = append(states, r.from+">"+r.to)
	}
	if !slices.Contains(states, "deleted>purging") || len(h) == 0 || h[len(h)-1].to != "purged" || h[len(h)-1].actor != "worker" {
		t.Errorf("W5 W6 history = %v, want deleted>purging and last purging>purged by the worker", states)
	}

	// W7a: an unmanaged vfolder goes without a folder operation.
	u := s.mkIn(s.tu1, "w7a", s.p1)
	s.waitVF(u, "ready")
	s.sql(`UPDATE vfolders SET storage_volume_id = NULL, unmanaged_path = '/data/w7a' WHERE id = $1`, u)
	s.expect(s.tu1, "POST "+"/vfolders/"+u+"/delete", "", http.StatusOK)
	s.expect(s.tu1, "POST "+"/vfolders/"+u+"/purge", `{}`, http.StatusAccepted)
	waitUntil(t, "W7a the unmanaged row to go", waitFor, func() bool { return s.do("admin", http.MethodGet, "/vfolders/"+u, "").status == http.StatusNotFound })
	if n := s.count(`SELECT count(*) FROM runtime_objects WHERE external_kind = 'storage_operation' AND external_id LIKE '%' || $1`, u); n != 0 {
		t.Errorf("W7a storage operations of an unmanaged vfolder = %d, want 0", n)
	}

	// W7b: the auto mount of a purged vfolder goes.
	b := s.mkIn(s.tu1, "w7b", s.p1)
	s.waitVF(b, "ready")
	am := idOf(t, s.expect("admin", "POST "+"/vfolder-auto-mounts", fmt.Sprintf(`{"vfolder_id":%q,"project_id":%q,"mount_destination":"w7b","mount_permission":"read_only"}`, b, s.p1), http.StatusCreated).body)
	s.expect(s.tu1, "POST "+"/vfolders/"+b+"/delete", "", http.StatusOK)
	s.expect(s.tu1, "POST "+"/vfolders/"+b+"/purge", `{}`, http.StatusAccepted)
	waitUntil(t, "W7b the purged row to go", waitFor, func() bool { return s.do("admin", http.MethodGet, "/vfolders/"+b, "").status == http.StatusNotFound })
	s.check("W7b the auto mount", s.do("admin", http.MethodGet, "/vfolder-auto-mounts/"+am, ""), http.StatusNotFound, "")

	// W12: a purge request written without NOTIFY is found by the next poll (1s in the tests).
	c := s.mkIn(s.tu1, "w12", s.p1)
	s.waitVF(c, "ready")
	s.expect(s.tu1, "POST "+"/vfolders/"+c+"/delete", "", http.StatusOK)
	s.sql(`UPDATE vfolders SET desired_state = 'purged' WHERE id = $1`, c)
	waitUntil(t, "W12 the polled purge", 10*time.Second, func() bool { return s.do("admin", http.MethodGet, "/vfolders/"+c, "").status == http.StatusNotFound })

	// W7: purging waits for the session that mounts the vfolder; force does not wait.
	m := s.mkIn("admin", "w7", s.project)
	s.waitVF(m, "ready")
	sess := idOf(t, s.expect("admin", "POST "+"/sessions", withMount(s.sessionBody("w7", s.image, 1), m), http.StatusCreated).body)
	s.waitSession(sess, "running")
	s.sql(`UPDATE vfolders SET state = 'deleted', deleted_at = now(), desired_state = 'purged' WHERE id = $1`, m)
	s.waitVF(m, "purging")
	s.stays("W7 the purging vfolder of a running session", func() bool { return s.do("admin", http.MethodGet, "/vfolders/"+m, "").status == http.StatusOK })
	s.expect("admin", "POST "+"/vfolders/"+m+"/purge", `{"force":true}`, http.StatusAccepted)
	waitUntil(t, "W7 the forced purge", waitFor, func() bool { return s.do("admin", http.MethodGet, "/vfolders/"+m, "").status == http.StatusNotFound })
	s.expect("admin", "POST "+"/sessions/"+sess+"/terminate", `{}`, http.StatusAccepted)
	s.waitSession(sess, "terminated")
}

// projectAdmin makes a member of the project that holds the project_admin role of it.
func (s *spec) projectAdmin(project string) (string, string) {
	s.t.Helper()
	id, token := s.newUser("pa", "user", project)
	var role string
	if err := s.pool.QueryRow(s.t.Context(), `SELECT id::text FROM roles WHERE scope_type = 'project' AND scope_id = $1 AND name LIKE 'project_admin%'`, project).Scan(&role); err != nil {
		s.t.Fatalf("the project_admin role of %s: %v", project, err)
	}
	s.expect("admin", "POST "+"/role-users/link", fmt.Sprintf(`{"role_id":%q,"user_id":%q}`, role, id), http.StatusOK)
	return id, token
}

func TestSpecMountPolicy(t *testing.T) {
	s := newSpec(t, worldOptions{})
	_, tpa := s.projectAdmin(s.p1)
	a := s.mkIn(s.tu1, "a", s.p1)
	b := s.mkIn(s.tu1, "b", s.pp1)
	s.waitVF(a, "ready")
	s.waitVF(b, "ready")
	put := func(token, vf, user, perm string) reply {
		return s.do(token, http.MethodPut, "/vfolders/"+vf+"/mount-policies/"+user, `{"permission":"`+perm+`"}`)
	}
	policies := func(token, vf string) ([]string, string) {
		data, code := s.gql(token, `query($id: UUID!) { vfolder(id: $id) { mountPolicies { items { userId permission } } } }`, map[string]any{"id": vf})
		if code != "" {
			return nil, code
		}
		v, _ := data["vfolder"].(map[string]any)
		if v == nil {
			return nil, "null"
		}
		items, _ := v["mountPolicies"].(map[string]any)["items"].([]any)
		var out []string
		for _, it := range items {
			m := it.(map[string]any)
			out = append(out, fmt.Sprint(m["userId"], "=", m["permission"]))
		}
		return out, ""
	}
	// M1, M2
	s.check("M1 PA puts U2 read_only", put(tpa, a, s.u2, "read_only"), http.StatusOK, "")
	if got, _ := policies(s.tu1, a); !slices.Contains(got, s.u2+"=READ_ONLY") && !slices.Contains(got, s.u2+"=read_only") {
		t.Errorf("M1 policies = %v, want U2 read_only", got)
	}
	s.check("M2 read_write", put(tpa, a, s.u2, "read_write"), http.StatusOK, "")
	// M3
	s.check("M3 the owner of a personal vfolder", put("admin", b, s.u1, "read_only"), http.StatusBadRequest, "")
	// M5 the superadmin and the owner of a personal vfolder
	s.check("M5 SA", put("admin", a, s.u3, "read_write"), http.StatusOK, "")
	s.check("M5 U1 on PP1", put(s.tu1, b, s.u2, "read_write"), http.StatusOK, "")
	// M4, M5: U2 has the UPDATE of a project member and a read_only policy.
	s.check("M5 U2 to read_only", put(tpa, a, s.u2, "read_only"), http.StatusOK, "")
	s.check("M4 U2 to itself", put(s.tu2, a, s.u2, "read_write"), http.StatusForbidden, "")
	// The rule lets a user who governs the vfolders of the project with UPDATE raise a policy,
	// and the project_member preset gives every member that UPDATE: the spec expects 403.
	s.check("M5 U2 (read_only) raises U3 to read_write", put(s.tu2, a, s.u3, "read_write"), http.StatusForbidden, "")
	// M6
	r := s.do(tpa, http.MethodPost, "/vfolders/"+a+"/mount-policies/"+s.u3+"/purge", "")
	s.check("M6 purge a policy", r, http.StatusOK, "")
	s.check("M6 purge a policy that is not there", s.do(tpa, http.MethodPost, "/vfolders/"+a+"/mount-policies/"+s.u3+"/purge", ""), http.StatusNotFound, "")
	// M7
	if _, code := policies(s.tu3, a); code == "" {
		t.Errorf("M7 U3 reads the mount policies of A, want a refusal")
	}
	// M8
	mountOf := func(token, vf string) string {
		r := s.do(token, http.MethodGet, "/vfolders/"+vf, "")
		if r.status != http.StatusOK {
			return fmt.Sprint(r.status)
		}
		return r.str("mount_permission")
	}
	for _, c := range []struct{ who, token, vf, want string }{
		{"U3 on A", s.tu3, a, "403"}, {"U1 on B", s.tu1, b, "read_write"}, {"U2 on A", s.tu2, a, "read_only"}, {"PA on A", tpa, a, "read_write"},
	} {
		if got := mountOf(c.token, c.vf); got != c.want {
			t.Errorf("M8 %s = %s, want %s", c.who, got, c.want)
		}
	}
}

func TestSpecBulk(t *testing.T) {
	s := newSpec(t, worldOptions{})
	vol := s.volume
	item := func(name string) string {
		return fmt.Sprintf(`{"name":%q,"project_id":%q,"storage_volume_id":%q}`, name, s.p1, vol)
	}
	counts := func(r reply) (int, int) {
		ok, _ := r.body["successes"].([]any)
		bad, _ := r.body["failed"].([]any)
		return len(ok), len(bad)
	}
	// B1 create, B4 the index of the failed item.
	r := s.expect(s.tu1, "POST "+"/vfolders/partial-bulk-create", fmt.Sprintf(`{"items":[%s,%s,%s]}`, item("b1"), item("b1"), item("b2")), http.StatusOK)
	if ok, bad := counts(r); ok != 2 || bad != 1 {
		t.Fatalf("B1 create = %v, want 2 successes and 1 failure", r.body)
	}
	if f := r.body["failed"].([]any)[0].(map[string]any); fmt.Sprint(f["index"]) != "1" {
		t.Errorf("B4 failed item = %v, want index 1", f)
	}
	var ids []string
	for _, it := range r.body["successes"].([]any) {
		ids = append(ids, fmt.Sprint(it.(map[string]any)["id"]))
	}
	for _, id := range ids {
		s.waitVF(id, "ready")
	}
	other := s.mkIn(s.tu3, "other", s.personalProject(s.u3))
	s.waitVF(other, "ready")
	// B1 update: a duplicate name fails.
	r = s.expect(s.tu1, "POST "+"/vfolders/partial-bulk-update", fmt.Sprintf(`{"items":[{"id":%q,"input":{"cloneable":true}},{"id":%q,"input":{"name":"b1"}}]}`, ids[0], ids[1]), http.StatusOK)
	if ok, bad := counts(r); ok != 1 || bad != 1 {
		t.Errorf("B1 update = %v, want 1 success and 1 failure", r.body)
	}
	// B5 delete: the vfolder of U3 fails alone.
	r = s.expect(s.tu1, "POST "+"/vfolders/partial-bulk-delete", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, ids[0], ids[1], other), http.StatusOK)
	if ok, bad := counts(r); ok != 2 || bad != 1 {
		t.Errorf("B5 delete = %v, want 2 successes and 1 failure", r.body)
	}
	// B1 restore: the ready vfolder of U3 fails.
	r = s.expect(s.tu1, "POST "+"/vfolders/partial-bulk-restore", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, ids[0], ids[1], other), http.StatusOK)
	if ok, bad := counts(r); ok != 2 || bad != 1 {
		t.Errorf("B1 restore = %v, want 2 successes and 1 failure", r.body)
	}
	// B2 all fail: purge of ready vfolders.
	r = s.expect(s.tu1, "POST "+"/vfolders/partial-bulk-purge", fmt.Sprintf(`{"ids":[%q,%q]}`, ids[0], ids[1]), http.StatusAccepted)
	if ok, bad := counts(r); ok != 0 || bad != 2 {
		t.Errorf("B2 purge = %v, want 2 failures", r.body)
	}
	// B3
	for _, body := range []string{`{"ids":[]}`, fmt.Sprintf(`{"ids":[%q,%q]}`, ids[0], ids[0]), `{"ids":[` + strings.TrimSuffix(strings.Repeat(`"019b0000-0000-7000-8000-000000000001",`, 101), ",") + `]}`} {
		s.check("B3 delete "+body[:min(len(body), 30)], s.do(s.tu1, http.MethodPost, "/vfolders/partial-bulk-delete", body), http.StatusBadRequest, "")
	}
	// B6
	s.stopWorker()
	s.expect(s.tu1, "POST "+"/vfolders/partial-bulk-delete", fmt.Sprintf(`{"ids":[%q,%q]}`, ids[0], ids[1]), http.StatusOK)
	r = s.expect(s.tu1, "POST "+"/vfolders/partial-bulk-purge", fmt.Sprintf(`{"ids":[%q,%q],"force":true}`, ids[0], ids[1]), http.StatusAccepted)
	if ok, _ := counts(r); ok != 2 {
		t.Errorf("B6 purge = %v, want 2 successes", r.body)
	}
	if n := s.count(`SELECT count(*) FROM vfolders WHERE id = ANY($1::uuid[]) AND desired_state = 'purged' AND force_requested_at IS NOT NULL`, ids); n != 2 {
		t.Errorf("B6 purge requests with force = %d, want 2", n)
	}
}

func TestSpecContract(t *testing.T) {
	s := newSpec(t, worldOptions{})
	dup := s.mkIn(s.tu1, "dup", s.p1)
	s.waitVF(dup, "ready")
	body := fmt.Sprintf(`{"name":"dup","project_id":%q,"storage_volume_id":%q}`, s.p1, s.volume)
	// X1
	rest := s.do(s.tu1, http.MethodPost, "/vfolders", body)
	_, code := s.gql(s.tu1, `mutation($in: CreateVFolderInput!) { createVFolder(input: $in) { entityId } }`,
		map[string]any{"in": map[string]any{"name": "dup", "projectId": s.p1, "storageVolumeId": s.volume}})
	if rest.code() == "" || rest.code() != code || !strings.HasPrefix(rest.header.Get("Content-Type"), "application/problem+json") {
		t.Errorf("X1 REST %s (%s), GQL %s, want the same code and problem+json", rest.code(), rest.header.Get("Content-Type"), code)
	}
	// X2
	r := s.do(s.tu1, http.MethodPost, "/vfolders", `{"name":"`+strings.Repeat("a", 129)+`"}`)
	errs, _ := r.body["data"].(map[string]any)["errors"].([]any)
	if r.code() != "request_validate_bad-request" || len(errs) == 0 || !strings.Contains(fmt.Sprint(errs[0]), "name") {
		t.Errorf("X2 = %v, want request_validate_bad-request with the field name", r.body)
	}
	// X3: a success, a refusal and a failure, each audited.
	before := len(s.audits("create_vfolder", ""))
	s.check("X3 success", s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"x3","project_id":%q,"storage_volume_id":%q}`, s.p1, s.volume)), http.StatusCreated, "")
	s.check("X3 refusal", s.do(s.tu3, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"x3","project_id":%q,"storage_volume_id":%q}`, s.p1, s.volume)), http.StatusForbidden, "")
	s.check("X3 failure", s.do(s.tu1, http.MethodPost, "/vfolders", body), http.StatusConflict, "")
	if got := s.audits("create_vfolder", ""); len(got)-before != 3 {
		t.Errorf("X3 audit rows of create_vfolder = %v (from %d), want 3 more", got, before)
	} else {
		t.Logf("X3 audit statuses: %v", got[before:])
	}
	// X5: the middleware answers a request it cannot authenticate before the vfolder handler,
	// so the code is the one of the authentication, not vfolder_<operation>_unauthorized.
	for _, p := range []struct{ method, path, op string }{
		{http.MethodPost, "/vfolders", "create"}, {http.MethodGet, "/vfolders/" + dup, "get"}, {http.MethodPatch, "/vfolders/" + dup, "update"},
		{http.MethodPost, "/vfolders/" + dup + "/delete", "soft-delete"}, {http.MethodPost, "/vfolders/search", "search"},
	} {
		r := s.do("", p.method, p.path, `{}`)
		if r.status != http.StatusUnauthorized || r.code() != "auth_authenticate_unauthorized" {
			t.Errorf("X5 %s %s (%s) without a token = %d %s, want 401 auth_authenticate_unauthorized", p.method, p.path, p.op, r.status, r.code())
		}
	}
	// X6
	a := s.mkIn(s.tu3, "x6", s.personalProject(s.u3))
	s.waitVF(a, "ready")
	s.check("X6 SA update", s.do("admin", http.MethodPatch, "/vfolders/"+a, `{"cloneable":true}`), http.StatusOK, "")
	s.check("X6 MON get", s.do(s.tmo, http.MethodGet, "/vfolders/"+a, ""), http.StatusOK, "")
	s.check("X6 MON search", s.do(s.tmo, http.MethodPost, "/vfolders/search", `{}`), http.StatusOK, "")
	s.check("X6 MON update", s.do(s.tmo, http.MethodPatch, "/vfolders/"+a, `{"cloneable":false}`), http.StatusForbidden, "")
	// X7: the file token is implemented, after the check of the input; a manager with no
	// Storage Proxy configured, as in this world, answers not implemented.
	s.check("X7 unknown operation", s.do(s.tu1, http.MethodPost, "/vfolders/"+dup+"/file-token", `{"operations":["copy"]}`), http.StatusBadRequest, "")
	s.check("X7 no Storage Proxy configured", s.do(s.tu1, http.MethodPost, "/vfolders/"+dup+"/file-token", `{"operations":["download"]}`), http.StatusNotImplemented, "")
}

func TestSpecAutoMount(t *testing.T) {
	s := newSpec(t, worldOptions{})
	a := s.mkIn(s.tu1, "a", s.p1)
	b := s.mkIn(s.tu1, "b", s.p1)
	s.waitVF(a, "ready")
	s.waitVF(b, "ready")
	// A1
	am := idOf(t, s.expect("admin", "POST "+"/vfolder-auto-mounts", fmt.Sprintf(`{"vfolder_id":%q,"project_id":%q,"mount_destination":"data","mount_permission":"read_only"}`, a, s.p1), http.StatusCreated).body)
	s.expect("admin", "GET "+"/vfolder-auto-mounts/"+am, "", http.StatusOK)
	s.expect("admin", "POST "+"/vfolder-auto-mounts/search", `{}`, http.StatusOK)
	s.expect("admin", "PATCH "+"/vfolder-auto-mounts/"+am, `{"mount_permission":"read_write"}`, http.StatusOK)
	// A3
	r := s.expect("admin", "POST "+"/vfolders/search", fmt.Sprintf(`{"filter":{"project_id":{"equals":%q},"auto_mounts":{"some":{"mount_destination":{"equals":"data"}}}}}`, s.p1), http.StatusOK)
	items, _ := r.body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != a {
		t.Errorf("A3 vfolders with an auto mount = %v, want only %s", items, a)
	}
	// A2
	s.expect("admin", "POST "+"/vfolder-auto-mounts/"+am+"/delete", "", http.StatusOK)
	s.expect("admin", "POST "+"/vfolder-auto-mounts/"+am+"/restore", "", http.StatusOK)
	s.expect("admin", "POST "+"/vfolder-auto-mounts/"+am+"/delete", "", http.StatusOK)
	s.check("A2 purge", s.do("admin", http.MethodPost, "/vfolder-auto-mounts/"+am+"/purge", `{}`), http.StatusOK, "")
}
