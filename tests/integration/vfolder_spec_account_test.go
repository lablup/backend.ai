//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Chapter 11 of vfolder-test-spec.ko.md: the account of the kernels the manager stores, and
// the mount items of chapter 12 the manager decides (K7b, K7c). The sessions are those of the
// user of the world in the project of the world, on the fake runtime.

// account is the account of a kernel: uid and main gid as text, NULL as "-".
type account struct {
	uid, gid string
	groups   []int32
}

// accountWorld is a world with a fake runtime and the profiles of the spec.
type accountWorld struct {
	*world
	n int
}

func newAccountWorld(t *testing.T) *accountWorld {
	t.Helper()
	w := newWorldWith(t, worldOptions{runtime: fakeRuntime})
	if w.volume == "" {
		w.volume = w.addVolume("local", "ready")
	}
	return &accountWorld{world: w}
}

// profile creates a session profile with the fields and returns its id.
func (a *accountWorld) profile(fields string) string {
	a.t.Helper()
	a.n++
	body := fmt.Sprintf(`{"name":"prof-%d"`, a.n)
	if fields != "" {
		body += "," + fields
	}
	return idOf(a.t, a.send(http.MethodPost, "/session-profiles", body+"}", http.StatusCreated))
}

// session creates a session of the world with the body change applied and returns the reply.
func (a *accountWorld) session(kernels int, change func(string) string) reply {
	a.t.Helper()
	a.n++
	body := a.sessionBody(fmt.Sprintf("acc-%d", a.n), a.image, kernels)
	if change != nil {
		body = change(body)
	}
	return a.do("admin", http.MethodPost, "/sessions", body)
}

// accounts creates a session and returns the account of each kernel.
func (a *accountWorld) accounts(kernels int) []account {
	a.t.Helper()
	r := a.session(kernels, nil)
	if r.status != http.StatusCreated {
		a.t.Fatalf("create a session: %d %v", r.status, r.body)
	}
	return a.kernelAccounts(idOf(a.t, r.body))
}

func (a *accountWorld) kernelAccounts(session string) []account {
	a.t.Helper()
	rows, err := a.pool.Query(a.t.Context(), `SELECT COALESCE(uid::text, '-'), COALESCE(main_gid::text, '-'), supplementary_gids FROM kernels WHERE session_id = $1 ORDER BY cluster_idx`, session)
	if err != nil {
		a.t.Fatal(err)
	}
	defer rows.Close()
	var out []account
	for rows.Next() {
		var k account
		if err := rows.Scan(&k.uid, &k.gid, &k.groups); err != nil {
			a.t.Fatal(err)
		}
		out = append(out, k)
	}
	return out
}

func (a *accountWorld) one() account {
	a.t.Helper()
	ks := a.accounts(1)
	if len(ks) != 1 {
		a.t.Fatalf("kernels = %v, want 1", ks)
	}
	return ks[0]
}

// clear removes the profiles and the personal values of the world.
func (a *accountWorld) clear() {
	a.t.Helper()
	for _, stmt := range []string{
		`UPDATE projects SET session_profile_id = NULL WHERE id = $1`,
		`UPDATE users SET session_profile_id = NULL, container_uid = NULL, container_main_gid = NULL, container_gids = NULL WHERE id = $1`,
	} {
		id := a.project
		if strings.HasPrefix(stmt, "UPDATE users") {
			id = a.user
		}
		if _, err := a.pool.Exec(a.t.Context(), stmt, id); err != nil {
			a.t.Fatal(err)
		}
	}
	for _, stmt := range []string{`UPDATE domains SET session_profile_id = NULL`, `UPDATE resource_groups SET session_profile_id = NULL`} {
		if _, err := a.pool.Exec(a.t.Context(), stmt); err != nil {
			a.t.Fatal(err)
		}
	}
}

func (a *accountWorld) setProject(p string) {
	a.send(http.MethodPatch, "/projects/"+a.project, fmt.Sprintf(`{"session_profile_id":%q}`, p), http.StatusOK)
}
func (a *accountWorld) setUser(p string) {
	a.send(http.MethodPatch, "/users/"+a.user, fmt.Sprintf(`{"session_profile_id":%q}`, p), http.StatusOK)
}
func (a *accountWorld) setDomain(p string) {
	if _, err := a.pool.Exec(a.t.Context(), `UPDATE domains SET session_profile_id = $1`, p); err != nil {
		a.t.Fatal(err)
	}
}
func (a *accountWorld) setGroup(p string) {
	a.send(http.MethodPatch, "/resource-groups/"+a.group, fmt.Sprintf(`{"session_profile_id":%q}`, p), http.StatusOK)
}

func TestSpecAccount(t *testing.T) {
	a := newAccountWorld(t)

	t.Run("G1 no uid anywhere", func(t *testing.T) {
		a.t = t
		if k := a.one(); k.uid != "-" || k.gid != "-" {
			t.Errorf("G1 = %+v, want NULL and NULL", k)
		}
	})
	t.Run("G2 the uid of the project profile", func(t *testing.T) {
		a.t = t
		a.setProject(a.profile(`"container_uid":1100`))
		if k := a.one(); k.uid != "1100" {
			t.Errorf("G2 = %+v, want uid 1100", k)
		}
		a.clear()
	})
	t.Run("G3 the order of the places", func(t *testing.T) {
		a.t = t
		a.setProject(a.profile(`"container_uid":1001`))
		a.send(http.MethodPatch, "/users/"+a.user, `{"container_uid":1002}`, http.StatusOK)
		a.setUser(a.profile(`"container_uid":1003`))
		a.setDomain(a.profile(`"container_uid":1004`))
		a.setGroup(a.profile(`"container_uid":1005`))
		removes := []string{
			`UPDATE projects SET session_profile_id = NULL WHERE id = '` + a.project + `'`,
			`UPDATE users SET container_uid = NULL WHERE id = '` + a.user + `'`,
			`UPDATE users SET session_profile_id = NULL WHERE id = '` + a.user + `'`,
			`UPDATE domains SET session_profile_id = NULL`,
		}
		for i, want := range []string{"1001", "1002", "1003", "1004", "1005"} {
			if k := a.one(); k.uid != want {
				t.Errorf("G3 step %d = %+v, want uid %s", i+1, k, want)
			}
			if i < len(removes) {
				if _, err := a.pool.Exec(t.Context(), removes[i]); err != nil {
					t.Fatal(err)
				}
			}
		}
		a.clear()
	})
	t.Run("G4 G5 the gid follows the uid", func(t *testing.T) {
		a.t = t
		a.setProject(a.profile(`"container_uid":1100`))
		a.setDomain(a.profile(`"container_main_gid":2000`))
		if k := a.one(); k.uid != "1100" || k.gid != "-" {
			t.Errorf("G4 = %+v, want uid 1100 and gid NULL", k)
		}
		a.clear()
		a.setUser(a.profile(`"container_main_gid":2100`))
		a.setDomain(a.profile(`"container_main_gid":2200`))
		if k := a.one(); k.gid != "2100" {
			t.Errorf("G5 = %+v, want gid 2100", k)
		}
		a.clear()
	})
	t.Run("G6 the supplementary gids join", func(t *testing.T) {
		a.t = t
		a.setProject(a.profile(`"supplementary_gids":[10,11]`))
		a.setDomain(a.profile(`"supplementary_gids":[11,12]`))
		k := a.one()
		got := slices.Clone(k.groups)
		slices.Sort(got)
		if !slices.Equal(got, []int32{10, 11, 12}) {
			t.Errorf("G6 = %v, want [10 11 12]", k.groups)
		}
		a.clear()
	})
	t.Run("G8 G9 the uid range of the resource policies", func(t *testing.T) {
		a.t = t
		userPolicy := idOf(t, a.send(http.MethodPost, "/resource-policies", `{"name":"u-range","total_resource_slots":[],"default_for_unspecified":"unlimited","container_uid_min":1000,"container_uid_max":1999}`, http.StatusCreated))
		projectPolicy := idOf(t, a.send(http.MethodPost, "/resource-policies", `{"name":"p-range","total_resource_slots":[],"default_for_unspecified":"unlimited","container_uid_min":2000,"container_uid_max":2999}`, http.StatusCreated))
		a.send(http.MethodPatch, "/users/"+a.user, fmt.Sprintf(`{"resource_policy_id":%q}`, userPolicy), http.StatusOK)
		a.send(http.MethodPatch, "/projects/"+a.project, fmt.Sprintf(`{"resource_policy_id":%q}`, projectPolicy), http.StatusOK)
		// G9
		if r := a.session(1, nil); r.status != http.StatusCreated {
			t.Errorf("G9 no uid with ranges = %d %v, want 201", r.status, r.body)
		}
		a.setProject(a.profile(`"container_uid":1500`))
		if r := a.session(1, nil); r.status != http.StatusBadRequest {
			t.Errorf("G8 uid 1500 out of the project range = %d %v, want 400", r.status, r.body)
		}
		a.send(http.MethodPatch, "/resource-policies/"+projectPolicy, `{"container_uid_min":1000,"container_uid_max":2999}`, http.StatusOK)
		if r := a.session(1, nil); r.status != http.StatusCreated {
			t.Errorf("G8 uid 1500 in both ranges = %d %v, want 201", r.status, r.body)
		}
		a.send(http.MethodPatch, "/users/"+a.user, fmt.Sprintf(`{"resource_policy_id":%q}`, a.policyID()), http.StatusOK)
		a.send(http.MethodPatch, "/projects/"+a.project, fmt.Sprintf(`{"resource_policy_id":%q}`, a.policyID()), http.StatusOK)
		a.clear()
	})
	t.Run("G10 G11 the checks of the inputs", func(t *testing.T) {
		a.t = t
		r := a.do("admin", http.MethodPost, "/resource-policies", `{"name":"bad-range","total_resource_slots":[],"default_for_unspecified":"unlimited","container_uid_min":2000,"container_uid_max":1000}`)
		a.check("G10 create min > max", r, http.StatusBadRequest, "")
		ok := idOf(t, a.send(http.MethodPost, "/resource-policies", `{"name":"ok-range","total_resource_slots":[],"default_for_unspecified":"unlimited"}`, http.StatusCreated))
		a.check("G10 update min > max", a.do("admin", http.MethodPatch, "/resource-policies/"+ok, `{"container_uid_min":2000,"container_uid_max":1000}`), http.StatusBadRequest, "")
		a.check("G11 uid -1", a.do("admin", http.MethodPost, "/session-profiles", `{"name":"neg-uid","container_uid":-1}`), http.StatusBadRequest, "")
		a.check("G11 gid -1", a.do("admin", http.MethodPost, "/session-profiles", `{"name":"neg-gid","container_main_gid":-1}`), http.StatusBadRequest, "")
		gids := func(n int) string {
			s := make([]string, n)
			for i := range s {
				s[i] = fmt.Sprint(3000 + i)
			}
			return strings.Join(s, ",")
		}
		a.check("G11 101 gids", a.do("admin", http.MethodPost, "/session-profiles", `{"name":"gids-101","supplementary_gids":[`+gids(101)+`]}`), http.StatusBadRequest, "")
		a.check("G11 100 gids", a.do("admin", http.MethodPost, "/session-profiles", `{"name":"gids-100","supplementary_gids":[`+gids(100)+`]}`), http.StatusCreated, "")
	})
	t.Run("G12 a kernel keeps the uid it was made with", func(t *testing.T) {
		a.t = t
		p := a.profile(`"container_uid":1100`)
		a.setProject(p)
		r := a.session(1, nil)
		if r.status != http.StatusCreated {
			t.Fatalf("G12 session: %d %v", r.status, r.body)
		}
		a.send(http.MethodPatch, "/session-profiles/"+p, `{"container_uid":1200}`, http.StatusOK)
		if k := a.kernelAccounts(idOf(t, r.body)); len(k) != 1 || k[0].uid != "1100" {
			t.Errorf("G12 the first session after the change = %+v, want 1100", k)
		}
		if k := a.one(); k.uid != "1200" {
			t.Errorf("G12 a new session = %+v, want 1200", k)
		}
		a.clear()
	})
	t.Run("G13 every kernel of a cluster", func(t *testing.T) {
		a.t = t
		a.setProject(a.profile(`"container_uid":1100,"container_main_gid":1100`))
		ks := a.accounts(3)
		if len(ks) != 3 {
			t.Fatalf("G13 kernels = %v, want 3", ks)
		}
		for _, k := range ks {
			if k.uid != "1100" || k.gid != "1100" {
				t.Errorf("G13 kernel = %+v, want 1100 and 1100", k)
			}
		}
		a.clear()
	})
	t.Run("G14 sudo needs every policy", func(t *testing.T) {
		a.t = t
		allow := idOf(t, a.send(http.MethodPost, "/resource-policies", `{"name":"sudo-yes","total_resource_slots":[],"default_for_unspecified":"unlimited","allow_sudo":true}`, http.StatusCreated))
		deny := idOf(t, a.send(http.MethodPost, "/resource-policies", `{"name":"sudo-no","total_resource_slots":[],"default_for_unspecified":"unlimited","allow_sudo":false}`, http.StatusCreated))
		a.send(http.MethodPatch, "/users/"+a.user, fmt.Sprintf(`{"resource_policy_id":%q}`, allow), http.StatusOK)
		a.send(http.MethodPatch, "/projects/"+a.project, fmt.Sprintf(`{"resource_policy_id":%q}`, deny), http.StatusOK)
		a.setProject(a.profile(`"use_sudo":true`))
		if r := a.session(1, nil); r.status != http.StatusBadRequest {
			t.Errorf("G14 sudo with the project policy denying = %d %v, want 400", r.status, r.body)
		}
		a.send(http.MethodPatch, "/projects/"+a.project, fmt.Sprintf(`{"resource_policy_id":%q}`, allow), http.StatusOK)
		if r := a.session(1, nil); r.status != http.StatusCreated {
			t.Errorf("G14 sudo with both allowing = %d %v, want 201", r.status, r.body)
		}
		a.clear()
	})
}

// policyID returns the id of the resource policy the world made first.
func (w *world) policyID() string {
	w.t.Helper()
	var id string
	if err := w.pool.QueryRow(w.t.Context(), `SELECT id::text FROM resource_policies WHERE name = 'default'`).Scan(&id); err != nil {
		w.t.Fatal(err)
	}
	return id
}

func TestSpecMountDecisions(t *testing.T) {
	a := newAccountWorld(t)
	ready := a.createVFolder("k7b")
	a.waitState("/vfolders/"+ready, "ready")
	// K7b: a mount with no permission is read only.
	r := a.session(1, func(body string) string {
		return strings.Replace(body, `{"project_id"`, fmt.Sprintf(`{"mounts":[{"vfolder_id":%q,"mount_destination":"/home/work/k7b"}],"project_id"`, ready), 1)
	})
	if r.status != http.StatusCreated {
		t.Fatalf("K7b session: %d %v", r.status, r.body)
	}
	var perm string
	if err := a.pool.QueryRow(t.Context(), `SELECT m.mount_perm FROM kernel_group_vfolder_mounts m JOIN kernel_groups g ON g.id = m.kernel_group_id WHERE g.session_id = $1`, idOf(t, r.body)).Scan(&perm); err != nil || perm != "ro" {
		t.Errorf("K7b mount_perm = %q (%v), want ro", perm, err)
	}
	// K7c: the states of the vfolder a session mounts.
	mount := func(id string) reply {
		return a.session(1, func(body string) string { return withMount(body, id) })
	}
	for _, c := range []struct {
		state string
		want  int
	}{{"deleted", http.StatusBadRequest}, {"purging", http.StatusBadRequest}, {"failed", http.StatusCreated}, {"creating", http.StatusCreated}} {
		id := a.createVFolder("k7c-" + c.state)
		a.waitState("/vfolders/"+id, "ready")
		_, err := a.pool.Exec(t.Context(), `UPDATE vfolders SET state = $2::text,
			deleted_at = CASE WHEN $2::text IN ('deleted', 'purging') THEN now() END,
			desired_state = CASE WHEN $2::text = 'purging' THEN 'purged' END WHERE id = $1`, id, c.state)
		if err != nil {
			t.Fatal(err)
		}
		if r := mount(id); r.status != c.want {
			t.Errorf("K7c mount a %s vfolder = %d %s, want %d", c.state, r.status, r.code(), c.want)
		}
	}
}
