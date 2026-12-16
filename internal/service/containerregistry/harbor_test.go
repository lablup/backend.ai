package containerregistryservice_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

// apiFront routes the paths below /api/ to api and the others to the registry fake.
func apiFront(t *testing.T, f *v2Fake, api http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			api(w, r)
			return
		}
		f.srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func harborTarget(url, typ string) registryclient.Target {
	return registryclient.Target{Type: typ, URL: url, SSLVerify: true, Namespace: "library", Credential: basic("admin", "pw")}
}

func TestHarborV2ScanListsTheRepositoriesOfTheProject(t *testing.T) {
	f := newV2Fake(t, basicHeaderOf("admin", "pw"))
	f.addImage("library/python", "1", "amd64", nil)
	f.addImage("library/team/tool", "2", "arm64", nil)
	var paths []string
	url := apiFront(t, f, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		if r.Header.Get("Authorization") != basicHeaderOf("admin", "pw") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v2.0/projects/library/repositories" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("Link", `</api/v2.0/projects/library/repositories?page=2&page_size=100>; rel="next"`)
			_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "library/python"}})
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "library/team/tool"}})
	})
	c := newClient(registryOptions())
	tg := harborTarget(url, "harbor2")
	first, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || first.Next != "2" || len(first.Images) != 1 || first.Images[0].Repository != "python" {
		t.Fatalf("first = %+v, err = %v", first, err)
	}
	second, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg, Cursor: first.Next})
	if err != nil || second.Next != "" || len(second.Images) != 1 || second.Images[0].Repository != "team/tool" || second.Images[0].Architecture != "aarch64" {
		t.Fatalf("second = %+v, err = %v", second, err)
	}
	tg.Credential = basic("admin", "wrong")
	stop, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || stop.Stop == nil || stop.Stop.Code != registryclient.StopAuth {
		t.Fatalf("wrong login = %+v, err = %v", stop, err)
	}
}

func TestHarborV2ScanStopsOnAProjectThatDoesNotExist(t *testing.T) {
	f := newV2Fake(t, "")
	url := apiFront(t, f, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	page, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: harborTarget(url, "harbor2")})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopSettings {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
}

func TestHarborV1ScanFindsTheProjectThenItsRepositories(t *testing.T) {
	f := newV2Fake(t, "")
	f.addImage("library/python", "1", "amd64", nil)
	url := apiFront(t, f, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/projects":
			if r.URL.Query().Get("name") != "library" {
				t.Errorf("project query = %q", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{"project_id": 7, "name": "library"}})
		case "/api/repositories":
			if r.URL.Query().Get("project_id") != "7" {
				t.Errorf("repository query = %q", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "library/python"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	tg := harborTarget(url, "harbor")
	tg.Credential = registryclient.Credential{}
	page, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || len(page.Images) != 1 || page.Images[0].Repository != "python" {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
}

// harborQuotaServer is the quota API of a Harbor project.
type harborQuotaServer struct {
	mu      sync.Mutex
	storage int64
	puts    []string
	deletes []string
}

func (h *harborQuotaServer) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r.Header.Get("Authorization") != basicHeaderOf("admin", "pw") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/v2.0/projects/library":
		_ = json.NewEncoder(w).Encode(map[string]any{"project_id": 7})
	case r.Method == http.MethodGet && r.URL.Path == "/api/v2.0/quotas":
		if r.URL.Query().Get("reference") != "project" || r.URL.Query().Get("reference_id") != "7" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 11, "hard": map[string]any{"storage": h.storage}}})
	case r.Method == http.MethodPut && r.URL.Path == "/api/v2.0/quotas/11":
		var body struct {
			Hard struct {
				Storage int64 `json:"storage"`
			} `json:"hard"`
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		h.storage = body.Hard.Storage
		h.puts = append(h.puts, string(b))
	case r.Method == http.MethodDelete:
		h.deletes = append(h.deletes, r.RequestURI)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestHarborQuotaReadsSetsAndRemovesTheQuotaOfTheProject(t *testing.T) {
	h := &harborQuotaServer{storage: -1}
	srv := httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(srv.Close)
	c := newClient(registryOptions())
	tg := harborTarget(srv.URL, "harbor2")

	q, err := c.Quota(t.Context(), tg)
	if err != nil || q.LimitBytes != nil {
		t.Fatalf("quota = %+v, err = %v", q, err)
	}
	if err := c.SetQuota(t.Context(), tg, 1<<30); err != nil {
		t.Fatal(err)
	}
	if len(h.puts) != 1 || h.puts[0] != `{"hard":{"storage":1073741824}}` {
		t.Fatalf("puts = %v", h.puts)
	}
	q, err = c.Quota(t.Context(), tg)
	if err != nil || q.LimitBytes == nil || *q.LimitBytes != 1<<30 {
		t.Fatalf("quota = %+v, err = %v", q, err)
	}
	if err := c.DeleteQuota(t.Context(), tg); err != nil {
		t.Fatal(err)
	}
	if h.storage != -1 {
		t.Fatalf("storage = %d, want -1", h.storage)
	}

	tg.Credential = basic("admin", "wrong")
	if err := c.SetQuota(t.Context(), tg, 5); err == nil || !strings.Contains(err.Error(), "status 401") {
		t.Fatalf("wrong login: err = %v", err)
	}
	other := harborTarget(srv.URL, "docker")
	if _, err := c.Quota(t.Context(), other); !errors.Is(err, registryclient.ErrUnsupported) {
		t.Fatalf("docker quota: err = %v", err)
	}
}

func TestHarborDeleteTagCallsTheArtifactAPIWithTheRepositoryEncodedTwice(t *testing.T) {
	h := &harborQuotaServer{}
	srv := httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(srv.Close)
	c := newClient(registryOptions())
	if err := c.DeleteTag(t.Context(), harborTarget(srv.URL, "harbor2"), "team/tool", "1.0"); err != nil {
		t.Fatal(err)
	}
	want := "/api/v2.0/projects/library/repositories/team%252Ftool/artifacts/1.0"
	if len(h.deletes) != 1 || h.deletes[0] != want {
		t.Fatalf("deletes = %v, want %s", h.deletes, want)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(gone.Close)
	if err := c.DeleteTag(t.Context(), harborTarget(gone.URL, "harbor2"), "x", "1"); err != nil {
		t.Fatalf("a tag that is gone: err = %v", err)
	}
	if err := c.DeleteTag(t.Context(), harborTarget(srv.URL, "docker"), "x", "1"); !errors.Is(err, registryclient.ErrUnsupported) {
		t.Fatalf("docker: err = %v", err)
	}
	tg := harborTarget(srv.URL, "harbor2")
	tg.Credential = basic("admin", "wrong")
	if err := c.DeleteTag(t.Context(), tg, "x", "1"); err == nil || !strings.Contains(err.Error(), "status 401") {
		t.Fatalf("wrong login: err = %v", err)
	}
}

func TestReachListsTheProjectsOfAHarborAccountAndRefusesAWrongLogin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != basicHeaderOf("admin", "pw") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v2.0/projects" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("Link", `</api/v2.0/projects?page=2>; rel="next"`)
			_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "library"}, {"name": "team"}})
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "team"}, {"name": "ml"}})
	}))
	t.Cleanup(srv.Close)
	c := newClient(registryOptions())
	got, ok, err := c.Reach(t.Context(), harborTarget(srv.URL, "harbor2"))
	if err != nil || !ok || strings.Join(got, ",") != "library,ml,team" {
		t.Fatalf("reach = %v, err = %v", got, err)
	}
	tg := harborTarget(srv.URL, "harbor2")
	tg.Credential = basic("admin", "wrong")
	if _, ok, err := c.Reach(t.Context(), tg); err != nil || ok {
		t.Fatalf("wrong login: ok = %v, err = %v", ok, err)
	}
}

func TestReachAndScanAcceptAnUntrustedCertificateOnlyWhenTheServerIsNotVerified(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "library"}})
	}))
	t.Cleanup(srv.Close)
	c := newClient(registryOptions())
	tg := registryclient.Target{Type: "harbor2", URL: srv.URL, SSLVerify: true, Namespace: "library"}
	if _, _, err := c.Reach(t.Context(), tg); err == nil {
		t.Fatal("a verified call accepted an untrusted certificate")
	}
	tg.SSLVerify = false
	got, _, err := c.Reach(t.Context(), tg)
	if err != nil || len(got) != 1 || got[0] != "library" {
		t.Fatalf("reach = %v, err = %v", got, err)
	}
}
