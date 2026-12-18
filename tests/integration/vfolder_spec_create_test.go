//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// Chapter 1 of vfolder-test-spec.ko.md: create.

func TestSpecCreate(t *testing.T) {
	s := newSpec(t, worldOptions{})
	vol := fmt.Sprintf(`"storage_volume_id":%q`, s.volume)

	t.Run("C1 a personal vfolder is creating, then ready", func(t *testing.T) {
		s.t = t
		r := s.expect(s.tu1, "POST "+"/vfolders", `{"name":"c1",`+vol+`}`, http.StatusCreated)
		if r.str("project_id") != s.pp1 || r.str("state") != "creating" || r.body["desired_state"] != nil || r.str("quota_scope_id") != "user:"+s.u1 {
			t.Errorf("created = %v, want PP1, creating, no desired state, user:<U1>", r.body)
		}
		s.waitVF(idOf(t, r.body), "ready")
	})
	t.Run("C2 a project vfolder has the quota scope of the project", func(t *testing.T) {
		s.t = t
		r := s.expect(s.tu1, "POST "+"/vfolders", fmt.Sprintf(`{"name":"c2","project_id":%q,%s}`, s.p1, vol), http.StatusCreated)
		if r.str("quota_scope_id") != "project:"+s.p1 {
			t.Errorf("quota scope = %s, want project:<P1>", r.str("quota_scope_id"))
		}
	})
	t.Run("C3 the defaults of usage mode and cloneable", func(t *testing.T) {
		s.t = t
		r := s.expect(s.tu1, "POST "+"/vfolders", `{"name":"c3",`+vol+`}`, http.StatusCreated)
		if r.str("usage_mode") != "general" || r.body["cloneable"] != false {
			t.Errorf("usage mode %v, cloneable %v, want general and false", r.body["usage_mode"], r.body["cloneable"])
		}
	})
	t.Run("C5 a model-store vfolder is a read-only model", func(t *testing.T) {
		s.t = t
		s.check("usage general", s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"c5a","project_id":%q,"usage_mode":"general",%s}`, s.pm, vol)), http.StatusBadRequest, "vfolder_create_bad-request")
		s.check("read_write", s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"c5b","project_id":%q,"default_mount_permission":"read_write",%s}`, s.pm, vol)), http.StatusBadRequest, "vfolder_create_bad-request")
		r := s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"c5c","project_id":%q,%s}`, s.pm, vol))
		s.check("neither", r, http.StatusCreated, "")
		if r.str("usage_mode") != "model" || r.str("default_mount_permission") != "read_only" {
			t.Errorf("model-store vfolder = %v, want model and read_only", r.body)
		}
		if r.status != http.StatusCreated {
			return
		}
		id := idOf(t, r.body)
		s.waitVF(id, "ready")
		// C5a
		s.check("C5a update to read_write", s.do("admin", http.MethodPatch, "/vfolders/"+id, `{"default_mount_permission":"read_write"}`), http.StatusBadRequest, "")
	})
	t.Run("C6 the length of the name", func(t *testing.T) {
		s.t = t
		s.check("empty", s.do(s.tu1, http.MethodPost, "/vfolders", `{"name":"",`+vol+`}`), http.StatusBadRequest, "")
		s.check("129", s.do(s.tu1, http.MethodPost, "/vfolders", `{"name":"`+strings.Repeat("a", 129)+`",`+vol+`}`), http.StatusBadRequest, "")
		s.check("128", s.do(s.tu1, http.MethodPost, "/vfolders", `{"name":"`+strings.Repeat("b", 128)+`",`+vol+`}`), http.StatusCreated, "")
	})
	t.Run("C7 reserved names", func(t *testing.T) {
		s.t = t
		for _, name := range []string{".ssh", "/home/work", ".bashrc", ".zsh_profile", ".jupyter", "/tmp"} {
			s.check(name, s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":%q,%s}`, name, vol)), http.StatusBadRequest, "")
		}
	})
	t.Run("C9 no volume and no default volume", func(t *testing.T) {
		s.t = t
		s.check("no volume", s.do(s.tu1, http.MethodPost, "/vfolders", `{"name":"c9"}`), http.StatusBadRequest, "")
	})
	t.Run("C10 an unknown and a deleted volume", func(t *testing.T) {
		s.t = t
		s.check("unknown", s.do(s.tu1, http.MethodPost, "/vfolders", `{"name":"c10a","storage_volume_id":"019b0000-0000-7000-8000-00000000ffff"}`), http.StatusNotFound, "")
		v3 := s.addVolume("v3", "deleted")
		s.check("deleted", s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"c10b","storage_volume_id":%q}`, v3)), http.StatusConflict, "")
	})
	t.Run("C11 a user no storage policy lets create", func(t *testing.T) {
		s.t = t
		policy := idOf(t, s.expect("admin", "POST "+"/storage-policies", `{"name":"no-create","permissions":["mount_in_session"]}`, http.StatusCreated).body)
		u, tok := s.newUser("c11", "user")
		s.expect("admin", "PATCH "+"/users/"+u, fmt.Sprintf(`{"storage_policy_id":%q}`, policy), http.StatusOK)
		s.check("forbidden", s.do(tok, http.MethodPost, "/vfolders", `{"name":"c11",`+vol+`}`), http.StatusForbidden, "vfolder_create_forbidden")
	})
	t.Run("C11a an unknown project", func(t *testing.T) {
		s.t = t
		body := `{"name":"c11a","project_id":"019b0000-0000-7000-8000-00000000fffe",` + vol + `}`
		// The gate asks the CREATE in the project before the store reads it: a user is refused,
		// and only the superadmin, whom the gate lets pass, sees that it does not exist.
		s.check("unknown project as U1", s.do(s.tu1, http.MethodPost, "/vfolders", body), http.StatusForbidden, "")
		s.check("unknown project as admin", s.do("admin", http.MethodPost, "/vfolders", body), http.StatusNotFound, "")
	})
	t.Run("C14 a user outside the project", func(t *testing.T) {
		s.t = t
		s.check("U3 in P1", s.do(s.tu3, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"c14","project_id":%q,%s}`, s.p1, vol)), http.StatusForbidden, "")
	})
	t.Run("C15 a user without a personal project", func(t *testing.T) {
		s.t = t
		u, tok := s.newUser("c15", "user")
		s.sql(`UPDATE projects SET type = 'general' WHERE type = 'personal' AND creator_id = $1`, u)
		s.check("no personal project", s.do(tok, http.MethodPost, "/vfolders", `{"name":"c15",`+vol+`}`), http.StatusNotFound, "")
	})
}

func TestSpecCreateDefaultMountPermission(t *testing.T) {
	s := newSpec(t, worldOptions{})
	vol := fmt.Sprintf(`"storage_volume_id":%q`, s.volume)
	n := 0
	perm := func(token, project string) string {
		n++
		body := fmt.Sprintf(`{"name":"c4-%d",%s}`, n, vol)
		if project != "" {
			body = fmt.Sprintf(`{"name":"c4-%d","project_id":%q,%s}`, n, project, vol)
		}
		return s.expect(token, "POST "+"/vfolders", body, http.StatusCreated).str("default_mount_permission")
	}
	profile := func(p string) string {
		n++
		return idOf(t, s.expect("admin", "POST "+"/storage-profiles", fmt.Sprintf(`{"name":"prof-%d","default_mount_permission":%q}`, n, p), http.StatusCreated).body)
	}
	if got, want := perm(s.tu1, ""), "none"; got != want {
		t.Errorf("C4 personal without profile = %s, want %s", got, want)
	}
	if got, want := perm(s.tu1, s.p1), "read_write"; got != want {
		t.Errorf("C4 project without profile = %s, want %s", got, want)
	}
	// The volume joins a storage group so the profiles of the group apply.
	group := idOf(t, s.expect("admin", "POST "+"/storage-groups", `{"name":"g1"}`, http.StatusCreated).body)
	s.sql(`UPDATE storage_volumes SET storage_group_id = $2 WHERE id = $1`, s.volume, group)

	steps := []struct {
		what string
		set  func(profile string)
		// personal and project say which vfolders the profile reaches.
		personal, project bool
	}{
		{"domain", func(p string) { s.sql(`UPDATE domains SET storage_profile_id = $2 WHERE id = $1`, s.domain, p) }, true, true},
		{"domain group", func(p string) {
			s.expect("admin", "PUT "+"/domain-storage-group-assignments/"+s.domain, fmt.Sprintf(`{"items":[{"storage_group_id":%q,"storage_profile_id":%q}]}`, group, p), http.StatusOK)
		}, true, true},
		{"project", func(p string) {
			s.expect("admin", "PATCH "+"/projects/"+s.p1, fmt.Sprintf(`{"storage_profile_id":%q}`, p), http.StatusOK)
		}, false, true},
		{"project group", func(p string) {
			s.expect("admin", "PUT "+"/project-storage-group-assignments/"+s.p1, fmt.Sprintf(`{"items":[{"storage_group_id":%q,"storage_profile_id":%q}]}`, group, p), http.StatusOK)
		}, false, true},
		{"user", func(p string) {
			s.expect("admin", "PATCH "+"/users/"+s.u1, fmt.Sprintf(`{"storage_profile_id":%q}`, p), http.StatusOK)
		}, true, false},
		{"user group", func(p string) {
			s.expect("admin", "PUT "+"/user-storage-group-assignments/"+s.u1, fmt.Sprintf(`{"items":[{"storage_group_id":%q,"storage_profile_id":%q}]}`, group, p), http.StatusOK)
		}, true, false},
	}
	values := []string{"read_only", "read_write", "none", "read_only", "read_write", "none"}
	personal, project := "none", "read_write"
	for i, st := range steps {
		st.set(profile(values[i]))
		if st.personal {
			personal = values[i]
		}
		if st.project {
			project = values[i]
		}
		if got := perm(s.tu1, ""); got != personal {
			t.Errorf("C4 after the %s profile, personal = %s, want %s", st.what, got, personal)
		}
		if got := perm(s.tu1, s.p1); got != project {
			t.Errorf("C4 after the %s profile, project = %s, want %s", st.what, got, project)
		}
	}
}

func TestSpecCreateConflicts(t *testing.T) {
	s := newSpec(t, worldOptions{noWorker: true})
	dup := s.mkIn(s.tu1, "dup", s.p1)
	try := func() reply {
		return s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"dup","project_id":%q,"storage_volume_id":%q}`, s.p1, s.volume))
	}
	// C8
	s.check("C8 creating", try(), http.StatusConflict, "vfolder_create_conflict")
	for _, state := range []string{"failed", "deleted"} {
		s.setState(dup, state)
		s.check("C8 "+state, try(), http.StatusConflict, "vfolder_create_conflict")
	}
	s.setState(dup, "purging")
	s.check("C8 purging", try(), http.StatusCreated, "")

	// C13
	s.sql(`UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, s.p1)
	s.check("C13 deleted project", s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"c13","project_id":%q,"storage_volume_id":%q}`, s.p1, s.volume)), http.StatusConflict, "")
}

func TestSpecCreateCountLimits(t *testing.T) {
	s := newSpec(t, worldOptions{noWorker: true})
	limit := func(name string, max int) string {
		return idOf(t, s.expect("admin", "POST "+"/storage-policies", fmt.Sprintf(`{"name":%q,"max_vfolder_count":%d,"permissions":["create","delete","mount_in_session"]}`, name, max), http.StatusCreated).body)
	}
	create := func(token, project, name string) reply {
		body := fmt.Sprintf(`{"name":%q,"storage_volume_id":%q}`, name, s.volume)
		if project != "" {
			body = fmt.Sprintf(`{"name":%q,"project_id":%q,"storage_volume_id":%q}`, name, project, s.volume)
		}
		return s.do(token, http.MethodPost, "/vfolders", body)
	}
	third := func(what, token, project, kind string) {
		for i := range 2 {
			s.check(fmt.Sprintf("C12 %s #%d", what, i+1), create(token, project, fmt.Sprintf("%s-%d", what, i)), http.StatusCreated, "")
		}
		r := create(token, project, what+"-3")
		s.check("C12 "+what+" #3", r, http.StatusConflict, "")
		if !strings.Contains(r.str("msg"), kind) {
			t.Errorf("C12 %s: message %q does not name the %s", what, r.str("msg"), kind)
		}
	}
	// the user total
	uu, tu := s.newUser("c12u", "user")
	s.expect("admin", "PATCH "+"/users/"+uu, fmt.Sprintf(`{"storage_policy_id":%q}`, limit("user2", 2)), http.StatusOK)
	third("user", tu, "", "user")
	// the project total
	p := s.newProject("c12p")
	s.expect("admin", "PATCH "+"/projects/"+p, fmt.Sprintf(`{"storage_policy_id":%q}`, limit("project2", 2)), http.StatusOK)
	third("project", "admin", p, "project")
	// the project on the storage group of the volume
	group := idOf(t, s.expect("admin", "POST "+"/storage-groups", `{"name":"g12"}`, http.StatusCreated).body)
	s.sql(`UPDATE storage_volumes SET storage_group_id = $2 WHERE id = $1`, s.volume, group)
	pg := s.newProject("c12g")
	s.expect("admin", "PUT "+"/project-storage-group-assignments/"+pg, fmt.Sprintf(`{"items":[{"storage_group_id":%q,"storage_policy_id":%q}]}`, group, limit("group2", 2)), http.StatusOK)
	third("group", "admin", pg, "storage group")
	// the domain total: the domain has 2+2+2 already, so its limit is the count plus 2.
	have := s.count(`SELECT count(*) FROM vfolders`)
	s.sql(`UPDATE domains SET storage_policy_id = $2 WHERE id = $1`, s.domain, limit("domain", have+2))
	pd := s.newProject("c12d")
	third("domain", "admin", pd, "domain")
}

func TestSpecCreateConcurrentLimit(t *testing.T) {
	s := newSpec(t, worldOptions{noWorker: true})
	policy := idOf(t, s.expect("admin", "POST "+"/storage-policies", `{"name":"five","max_vfolder_count":5,"permissions":["create","delete","mount_in_session"]}`, http.StatusCreated).body)
	s.expect("admin", "PATCH "+"/projects/"+s.p1, fmt.Sprintf(`{"storage_policy_id":%q}`, policy), http.StatusOK)
	codes := make([]int, 20)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			codes[i] = s.do(s.tu1, http.MethodPost, "/vfolders", fmt.Sprintf(`{"name":"c16-%d","project_id":%q,"storage_volume_id":%q}`, i, s.p1, s.volume)).status
		})
	}
	wg.Wait()
	created, conflict := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			conflict++
		}
	}
	if created != 5 || conflict != 15 {
		t.Errorf("C16 statuses = %v, want 5 created and 15 conflicts", codes)
	}
	if n := s.count(`SELECT count(*) FROM vfolders WHERE project_id = $1`, s.p1); n != 5 {
		t.Errorf("C16 vfolders of P1 = %d, want 5", n)
	}
}
