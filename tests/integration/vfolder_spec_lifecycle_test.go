//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

// Chapters 2 to 5 of vfolder-test-spec.ko.md: clone, read and search, update, and the delete
// lifecycle.

func TestSpecClone(t *testing.T) {
	s := newSpec(t, worldOptions{})
	src := s.mkIn(s.tu2, "src", s.p1)
	s.waitVF(src, "ready")
	s.expect(s.tu2, "PATCH "+"/vfolders/"+src, `{"cloneable":true}`, http.StatusOK)

	// CL1
	r := s.expect(s.tu1, "POST "+"/vfolders/"+src+"/clone", `{"name":"cl1"}`, http.StatusCreated)
	if r.str("project_id") != s.pp1 || r.str("storage_volume_id") != s.volume || r.str("state") != "creating" {
		t.Errorf("CL1 clone = %v, want PP1, the volume of src, creating", r.body)
	}
	var source string
	if err := s.pool.QueryRow(t.Context(), `SELECT source_vfolder_id::text FROM vfolders WHERE id = $1`, idOf(t, r.body)).Scan(&source); err != nil || source != src {
		t.Errorf("CL1 source_vfolder_id = %q (%v), want %s", source, err, src)
	}
	s.waitVF(idOf(t, r.body), "ready")

	// CL2 cloneable false and unmanaged; creating is below, with the worker stopped.
	plain := s.mkIn(s.tu2, "plain", s.p1)
	s.waitVF(plain, "ready")
	s.check("CL2 not cloneable", s.do(s.tu1, http.MethodPost, "/vfolders/"+plain+"/clone", `{"name":"cl2a"}`), http.StatusConflict, "")
	unmanaged := s.mkIn(s.tu2, "unmanaged", s.p1)
	s.waitVF(unmanaged, "ready")
	s.sql(`UPDATE vfolders SET cloneable = true, storage_volume_id = NULL, unmanaged_path = '/data/x' WHERE id = $1`, unmanaged)
	s.check("CL2 unmanaged", s.do(s.tu1, http.MethodPost, "/vfolders/"+unmanaged+"/clone", `{"name":"cl2b"}`), http.StatusConflict, "")
	// CL3
	// The gate asks the READ of the source before the store reads it, so a user is refused.
	s.check("CL3 unknown source as U1", s.do(s.tu1, http.MethodPost, "/vfolders/019b0000-0000-7000-8000-00000000fffd/clone", `{"name":"cl3"}`), http.StatusForbidden, "")
	s.check("CL3 unknown source as admin", s.do("admin", http.MethodPost, "/vfolders/019b0000-0000-7000-8000-00000000fffd/clone", `{"name":"cl3"}`), http.StatusNotFound, "")
	// CL4
	s.check("CL4 no READ", s.do(s.tu3, http.MethodPost, "/vfolders/"+src+"/clone", `{"name":"cl4"}`), http.StatusForbidden, "")

	s.stopWorker()
	// CL2 creating
	fresh := s.mkIn(s.tu2, "fresh", s.p1)
	s.sql(`UPDATE vfolders SET cloneable = true WHERE id = $1`, fresh)
	s.check("CL2 creating", s.do(s.tu1, http.MethodPost, "/vfolders/"+fresh+"/clone", `{"name":"cl2c"}`), http.StatusConflict, "")
	// CL5 and D3a: a source with a clone that is creating is not soft deleted.
	s.expect(s.tu1, "POST "+"/vfolders/"+src+"/clone", `{"name":"cl5"}`, http.StatusCreated)
	s.check("CL5 delete the source of a creating clone", s.do(s.tu2, http.MethodPost, "/vfolders/"+src+"/delete", ""), http.StatusConflict, "")
}

func TestSpecRead(t *testing.T) {
	s := newSpec(t, worldOptions{})
	a := s.mkIn(s.tu1, "a", s.pp1)
	b := s.mkIn(s.tu1, "b", s.pp1)
	f := s.mkIn(s.tu1, "f", s.pp1)
	for _, id := range []string{a, b, f} {
		s.waitVF(id, "ready")
	}
	s.expect(s.tu1, "POST "+"/vfolders/"+b+"/delete", "", http.StatusOK)
	s.setState(f, "failed")

	t.Run("R1 get a ready and a deleted vfolder, REST and GQL", func(t *testing.T) {
		s.t = t
		for _, id := range []string{a, b} {
			r := s.expect(s.tu1, "GET "+"/vfolders/"+id, "", http.StatusOK)
			data, code := s.gql(s.tu1, `query($id: UUID!) { vfolder(id: $id) { entityId name state } }`, map[string]any{"id": id})
			if code != "" {
				t.Errorf("R1 gql vfolder(%s): %s", id, code)
				continue
			}
			v, _ := data["vfolder"].(map[string]any)
			if v == nil || v["name"] != r.body["name"] || fmt.Sprint(v["state"]) == "" {
				t.Errorf("R1 gql %v, REST %v", v, r.body)
			}
		}
	})
	t.Run("R2 a vfolder of another user", func(t *testing.T) {
		s.t = t
		s.check("U3 get A", s.do(s.tu3, http.MethodGet, "/vfolders/"+a, ""), http.StatusForbidden, "")
		s.check("U3 unknown", s.do(s.tu3, http.MethodGet, "/vfolders/019b0000-0000-7000-8000-00000000fffc", ""), http.StatusForbidden, "")
		s.check("SA unknown", s.do("admin", http.MethodGet, "/vfolders/019b0000-0000-7000-8000-00000000fffc", ""), http.StatusNotFound, "")
	})
	t.Run("R3 the admin search", func(t *testing.T) {
		s.t = t
		s.check("SA", s.do("admin", http.MethodPost, "/vfolders/search", `{}`), http.StatusOK, "")
		s.check("MON", s.do(s.tmo, http.MethodPost, "/vfolders/search", `{}`), http.StatusOK, "")
		s.check("U1", s.do(s.tu1, http.MethodPost, "/vfolders/search", `{}`), http.StatusForbidden, "")
	})
	ids := func(r reply) []string {
		items, _ := r.body["items"].([]any)
		var out []string
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				out = append(out, fmt.Sprint(m["id"]))
			}
		}
		return out
	}
	t.Run("R4 R5 the state filter", func(t *testing.T) {
		s.t = t
		got := ids(s.expect("admin", "POST "+"/vfolders/search", fmt.Sprintf(`{"filter":{"project_id":{"equals":%q}}}`, s.pp1), http.StatusOK))
		if !slices.Equal(got, []string{a}) {
			t.Errorf("R4 without state = %v, want only %s", got, a)
		}
		got = ids(s.expect("admin", "POST "+"/vfolders/search", fmt.Sprintf(`{"filter":{"project_id":{"equals":%q},"state":{"in":["deleted"]}}}`, s.pp1), http.StatusOK))
		if !slices.Equal(got, []string{b}) {
			t.Errorf("R5 deleted = %v, want only %s", got, b)
		}
	})
	t.Run("R6 the scoped search", func(t *testing.T) {
		s.t = t
		s.check("empty scope", s.do(s.tu1, http.MethodPost, "/vfolders/scoped/search", `{"scope":{}}`), http.StatusBadRequest, "")
		s.check("P1 and PP2", s.do(s.tu1, http.MethodPost, "/vfolders/scoped/search", fmt.Sprintf(`{"scope":{"project_ids":[%q,%q]}}`, s.p1, s.pp2)), http.StatusForbidden, "")
	})
	t.Run("R7 my search has the shared vfolder", func(t *testing.T) {
		s.t = t
		shared := s.mkIn(s.tu2, "shared", s.pp2)
		s.waitVF(shared, "ready")
		share := s.expect(s.tu2, "POST "+"/entity-shares", fmt.Sprintf(`{"target_entity_type":"vfolder","target_entity_id":%q,"recipient":{"user_id":%q},"permissions":["read"]}`, shared, s.u1), http.StatusCreated)
		s.expect(s.tu1, "POST "+"/entity-shares/"+idOf(t, share.body)+"/accept", "", http.StatusOK)
		got := ids(s.expect(s.tu1, "POST "+"/vfolders/my/search", `{"limit":100}`, http.StatusOK))
		if !slices.Contains(got, a) || !slices.Contains(got, shared) {
			t.Errorf("R7 my search = %v, want %s and the shared %s", got, a, shared)
		}
	})
	t.Run("R8 the default page", func(t *testing.T) {
		s.t = t
		for i := range 12 {
			s.mkIn(s.tu1, fmt.Sprintf("r8-%d", i), s.p1)
		}
		body := fmt.Sprintf(`{"filter":{"project_id":{"equals":%q},"state":{"in":["creating","ready"]}}}`, s.p1)
		r := s.expect("admin", "POST "+"/vfolders/search", body, http.StatusOK)
		if n := len(ids(r)); n != 10 || fmt.Sprint(r.body["total_count"]) != "12" {
			t.Errorf("R8 page = %d items, total %v, want 10 and 12", n, r.body["total_count"])
		}
	})
}

func TestSpecUpdate(t *testing.T) {
	s := newSpec(t, worldOptions{})
	a := s.mkIn(s.tu1, "a", s.p1)
	b := s.mkIn(s.tu1, "b", s.p1)
	s.waitVF(a, "ready")
	s.waitVF(b, "ready")
	before := s.expect(s.tu1, "GET "+"/vfolders/"+a, "", http.StatusOK)

	// U1
	after := s.expect(s.tu1, "PATCH "+"/vfolders/"+a, `{"cloneable":true}`, http.StatusOK)
	if after.body["cloneable"] != true || after.body["name"] != before.body["name"] || after.body["default_mount_permission"] != before.body["default_mount_permission"] {
		t.Errorf("U1 update = %v, want only cloneable changed from %v", after.body, before.body)
	}
	// U2, U3
	s.check("U2 empty", s.do(s.tu1, http.MethodPatch, "/vfolders/"+a, `{}`), http.StatusBadRequest, "")
	for _, f := range []string{"name", "cloneable", "default_mount_permission"} {
		s.check("U3 null "+f, s.do(s.tu1, http.MethodPatch, "/vfolders/"+a, `{"`+f+`":null}`), http.StatusBadRequest, "")
	}
	// U5
	s.check("U5 the name of B", s.do(s.tu1, http.MethodPatch, "/vfolders/"+a, `{"name":"b"}`), http.StatusConflict, "")
	// U6
	s.check("U6 U3", s.do(s.tu3, http.MethodPatch, "/vfolders/"+a, `{"name":"x"}`), http.StatusForbidden, "")
	// U4
	s.stopWorker()
	creating := s.mkIn(s.tu1, "creating", s.p1)
	s.check("U4 creating", s.do(s.tu1, http.MethodPatch, "/vfolders/"+creating, `{"name":"x"}`), http.StatusConflict, "")
	s.expect(s.tu1, "POST "+"/vfolders/"+b+"/delete", "", http.StatusOK)
	s.check("U4 deleted", s.do(s.tu1, http.MethodPatch, "/vfolders/"+b, `{"name":"x"}`), http.StatusConflict, "")
	s.setState(b, "purging")
	s.check("U4 purging", s.do(s.tu1, http.MethodPatch, "/vfolders/"+b, `{"name":"x"}`), http.StatusConflict, "")
}

func TestSpecDelete(t *testing.T) {
	s := newSpec(t, worldOptions{runtime: fakeRuntime})
	mk := func(name string) string {
		id := s.mkIn(s.tu1, name, s.p1)
		s.waitVF(id, "ready")
		return id
	}
	a, f := mk("d1a"), mk("d1f")
	s.stopWorker()
	s.setState(f, "failed")
	// D1
	for id, from := range map[string]string{a: "ready", f: "failed"} {
		r := s.expect(s.tu1, "POST "+"/vfolders/"+id+"/delete", "", http.StatusOK)
		if r.str("state") != "deleted" || r.body["deleted_at"] == nil {
			t.Errorf("D1 delete %s = %v, want deleted with deleted_at", from, r.body)
		}
		h := s.history(id)
		if len(h) == 0 || h[len(h)-1].from != from || h[len(h)-1].to != "deleted" {
			t.Errorf("D1 history of the %s vfolder = %v, want the last %s -> deleted", from, h, from)
		}
	}
	// D5
	if r := s.expect(s.tu1, "POST "+"/vfolders/"+f+"/restore", "", http.StatusOK); r.str("state") != "failed" {
		t.Errorf("D5 restore of a failed vfolder = %s, want failed", r.str("state"))
	}
	// D2: a second delete changes nothing, also with a purge requested.
	rows := len(s.history(a))
	again := s.expect(s.tu1, "POST "+"/vfolders/"+a+"/delete", "", http.StatusOK)
	if again.str("state") != "deleted" || len(s.history(a)) != rows {
		t.Errorf("D2 the second delete = %v with %d history rows, want deleted and %d", again.body, len(s.history(a)), rows)
	}
	// D8
	p := s.expect(s.tu1, "POST "+"/vfolders/"+a+"/purge", `{}`, http.StatusAccepted)
	if p.str("desired_state") != "purged" {
		t.Errorf("D8 purge = %v, want desired_state purged", p.body)
	}
	s.check("D2 delete with a purge requested", s.do(s.tu1, http.MethodPost, "/vfolders/"+a+"/delete", ""), http.StatusOK, "")
	// D10: the purge requests that follow are idempotent; one history row, an audit row for
	// the first request and the first force.
	purgeRows := len(s.history(a))
	for i, body := range []string{`{}`, `{"force":true}`, `{"force":true}`} {
		s.check(fmt.Sprintf("D10 purge #%d", i+2), s.do(s.tu1, http.MethodPost, "/vfolders/"+a+"/purge", body), http.StatusAccepted, "")
	}
	if n := len(s.history(a)); n != purgeRows {
		t.Errorf("D10 history rows after the repeated purges = %d, want %d", n, purgeRows)
	}
	// The audit log has a row for each request; the history has one for the change.
	if got := s.audits("purge_vfolder", a); len(got) != 4 {
		t.Errorf("D10 audit rows of purge_vfolder = %v, want one for each of the 4 requests", got)
	}
	// D11
	s.check("D11 update", s.do(s.tu1, http.MethodPatch, "/vfolders/"+a, `{"name":"x"}`), http.StatusConflict, "")
	s.check("D7/D11 restore", s.do(s.tu1, http.MethodPost, "/vfolders/"+a+"/restore", ""), http.StatusConflict, "")
	// D3, D6
	creating := s.mkIn(s.tu1, "d3c", s.p1)
	s.check("D3 delete creating", s.do(s.tu1, http.MethodPost, "/vfolders/"+creating+"/delete", ""), http.StatusConflict, "")
	s.check("D6 restore creating", s.do(s.tu1, http.MethodPost, "/vfolders/"+creating+"/restore", ""), http.StatusConflict, "")
	s.setState(a, "purging")
	s.check("D3 delete purging", s.do(s.tu1, http.MethodPost, "/vfolders/"+a+"/delete", ""), http.StatusConflict, "")
	s.check("D6 restore purging", s.do(s.tu1, http.MethodPost, "/vfolders/"+a+"/restore", ""), http.StatusConflict, "")
	s.check("D10 purge purging", s.do(s.tu1, http.MethodPost, "/vfolders/"+a+"/purge", `{}`), http.StatusAccepted, "")

	s.startWorker()
	ready := mk("d6r")
	if r := s.expect(s.tu1, "POST "+"/vfolders/"+ready+"/restore", "", http.StatusOK); r.str("state") != "ready" {
		t.Errorf("D6 restore ready = %v", r.body)
	}
	// D9
	s.check("D9 purge ready", s.do(s.tu1, http.MethodPost, "/vfolders/"+ready+"/purge", `{}`), http.StatusConflict, "vfolder_purge_conflict")
	// D14
	s.check("D14 U3 delete", s.do(s.tu3, http.MethodPost, "/vfolders/"+ready+"/delete", ""), http.StatusForbidden, "")
	s.check("D14 U3 restore", s.do(s.tu3, http.MethodPost, "/vfolders/"+ready+"/restore", ""), http.StatusForbidden, "")
	s.check("D14 U3 purge", s.do(s.tu3, http.MethodPost, "/vfolders/"+ready+"/purge", `{}`), http.StatusForbidden, "")
	// D7: the project is deleted.
	d7 := mk("d7")
	s.expect(s.tu1, "POST "+"/vfolders/"+d7+"/delete", "", http.StatusOK)
	s.sql(`UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, s.p1)
	s.check("D7 restore in a deleted project", s.do(s.tu1, http.MethodPost, "/vfolders/"+d7+"/restore", ""), http.StatusConflict, "")
	s.sql(`UPDATE projects SET state = 'ready', deleted_at = NULL WHERE id = $1`, s.p1)
	// D15
	n := mk("n")
	s.expect(s.tu1, "POST "+"/vfolders/"+n+"/delete", "", http.StatusOK)
	s.check("D15 the name of a deleted vfolder", s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"n","project_id":%q,"storage_volume_id":%q}`, s.p1, s.volume)), http.StatusConflict, "")
	s.expect(s.tu1, "POST "+"/vfolders/"+n+"/purge", `{}`, http.StatusAccepted)
	waitUntil(t, "the purged vfolder row to go", waitFor, func() bool { return s.do("admin", http.MethodGet, "/vfolders/"+n, "").status == http.StatusNotFound })
	s.check("D15 the name after the purge", s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"n","project_id":%q,"storage_volume_id":%q}`, s.p1, s.volume)), http.StatusCreated, "")

	// D4: a running session that mounts the vfolder.
	// The session runs in the project of the world, so the vfolder is there too.
	m := s.mkIn("admin", "d4", s.project)
	s.waitVF(m, "ready")
	sess := idOf(t, s.expect("admin", "POST "+"/sessions", withMount(s.sessionBody("d4", s.image, 1), m), http.StatusCreated).body)
	s.waitSession(sess, "running")
	s.check("D4 delete a mounted vfolder", s.do("admin", http.MethodPost, "/vfolders/"+m+"/delete", ""), http.StatusConflict, "")
	s.expect("admin", "POST "+"/sessions/"+sess+"/terminate", `{}`, http.StatusAccepted)
	s.waitSession(sess, "terminated")
	s.check("D4 delete after the session", s.do("admin", http.MethodPost, "/vfolders/"+m+"/delete", ""), http.StatusOK, "")
}
