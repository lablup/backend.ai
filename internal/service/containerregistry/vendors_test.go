package containerregistryservice_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/registryclient"
	containerregistryservice "github.com/lablup/backend.ai/internal/service/containerregistry"
)

func TestGitHubScanListsThePackagesOfTheOwnerWithTheToken(t *testing.T) {
	f := newV2Fake(t, basicHeaderOf("token", "ghp"))
	f.addImage("lablup/python", "1", "amd64", nil)
	var gotPath string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		if r.Header.Get("Authorization") != "Bearer ghp" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "python"}})
	}))
	t.Cleanup(api.Close)
	c := newClient(containerregistryservice.Options{GitHubAPI: api.URL})
	tg := f.target("github", "lablup")
	tg.NamespaceSettings = settingsOf(t, `{"owner_kind":"orgs"}`)
	tg.Credential = registryclient.Credential{Kind: registryclient.KindToken, Secret: "ghp"}
	page, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || len(page.Images) != 1 || page.Images[0].Repository != "python" {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	if !strings.HasPrefix(gotPath, "/orgs/lablup/packages?") || !strings.Contains(gotPath, "package_type=container") {
		t.Errorf("path = %s", gotPath)
	}
	tg.Credential.Secret = "wrong"
	page, err = c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopAuth {
		t.Fatalf("wrong token: page = %+v, err = %v", page, err)
	}
	tg.NamespaceSettings = emptySettings()
	page, err = c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopSettings {
		t.Fatalf("no owner_kind: page = %+v, err = %v", page, err)
	}
}

func TestGitHubReachListsTheUserAndTheOrganizations(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ghp" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]string{"login": "alice"})
		case "/user/orgs":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"login": "lablup"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(api.Close)
	c := newClient(containerregistryservice.Options{GitHubAPI: api.URL})
	tg := registryclient.Target{Type: "github", URL: "https://ghcr.io", SSLVerify: true, Credential: registryclient.Credential{Kind: registryclient.KindToken, Secret: "ghp"}}
	got, ok, err := c.Reach(t.Context(), tg)
	if err != nil || !ok || strings.Join(got, ",") != "alice,lablup" {
		t.Fatalf("reach = %v, err = %v", got, err)
	}
	tg.Credential.Secret = "bad"
	if _, ok, err := c.Reach(t.Context(), tg); err != nil || ok {
		t.Fatalf("bad token: ok = %v, err = %v", ok, err)
	}
}

func TestGitLabScanListsTheRegistryRepositoriesOfTheProject(t *testing.T) {
	f := newV2Fake(t, basicHeaderOf("token", "glpat"))
	f.addImage("group/proj", "1", "amd64", nil)
	f.addImage("group/proj/sub", "2", "amd64", nil)
	var gotURI string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURI = r.URL.RequestURI()
		if r.Header.Get("PRIVATE-TOKEN") != "glpat" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{{"path": "group/proj"}, {"path": "group/proj/sub"}})
	}))
	t.Cleanup(api.Close)
	tg := f.target("gitlab", "group/proj")
	tg.ServerSettings = settingsOf(t, `{"api_endpoint":"`+api.URL+`"}`)
	tg.Credential = registryclient.Credential{Kind: registryclient.KindToken, Secret: "glpat"}
	c := newClient(registryOptions())
	page, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || len(page.Images) != 2 {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	if page.Images[0].Repository != "" || page.Images[1].Repository != "sub" {
		t.Errorf("repositories = %q, %q", page.Images[0].Repository, page.Images[1].Repository)
	}
	if !strings.HasPrefix(gotURI, "/api/v4/projects/group%2Fproj/registry/repositories?") {
		t.Errorf("uri = %s", gotURI)
	}
	tg.ServerSettings = emptySettings()
	page, err = c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopSettings {
		t.Fatalf("no api_endpoint: page = %+v, err = %v", page, err)
	}
}

func TestGitLabReachListsTheProjectsOfTheMember(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "glpat" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("membership") != "true" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{{"path_with_namespace": "group/proj"}})
	}))
	t.Cleanup(api.Close)
	tg := registryclient.Target{Type: "gitlab", URL: "https://registry.gitlab.example", SSLVerify: true,
		ServerSettings: settingsOf(t, `{"api_endpoint":"`+api.URL+`"}`),
		Credential:     registryclient.Credential{Kind: registryclient.KindToken, Secret: "glpat"}}
	c := newClient(registryOptions())
	got, _, err := c.Reach(t.Context(), tg)
	if err != nil || len(got) != 1 || got[0] != "group/proj" {
		t.Fatalf("reach = %v, err = %v", got, err)
	}
	tg.Credential.Secret = "bad"
	if _, ok, err := c.Reach(t.Context(), tg); err != nil || ok {
		t.Fatalf("bad token: ok = %v, err = %v", ok, err)
	}
}

// ecrAPI is the API of ECR: it takes a request signed with the access key.
type ecrAPI struct {
	t      *testing.T
	token  string
	region string
	calls  []string
}

func (e *ecrAPI) serve(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKID/") || !strings.Contains(auth, "/"+e.region+"/ecr/aws4_request") || r.Header.Get("X-Amz-Date") == "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"__type":"com.amazon.coral.service#UnrecognizedClientException","message":"bad keys"}`)
		return
	}
	target := r.Header.Get("X-Amz-Target")
	e.calls = append(e.calls, target)
	switch strings.TrimPrefix(target, "AmazonEC2ContainerRegistry_V20150921.") {
	case "GetAuthorizationToken":
		_ = json.NewEncoder(w).Encode(map[string]any{"authorizationData": []map[string]string{{"authorizationToken": e.token}}})
	case "DescribeRepositories":
		_ = json.NewEncoder(w).Encode(map[string]any{"repositories": []map[string]string{
			{"repositoryName": "lablup/python"}, {"repositoryName": "other/x"}, {"repositoryName": "lablup/team/tool"},
		}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestECRScanSignsTheRequestsAndLogsInWithTheAuthorizationToken(t *testing.T) {
	token := base64.StdEncoding.EncodeToString([]byte("AWS:ecrpw"))
	f := newV2Fake(t, "Basic "+token)
	f.addImage("lablup/python", "1", "amd64", nil)
	f.addImage("lablup/team/tool", "2", "amd64", nil)
	e := &ecrAPI{t: t, token: token, region: "eu-west-1"}
	api := httptest.NewServer(http.HandlerFunc(e.serve))
	t.Cleanup(api.Close)
	c := newClient(containerregistryservice.Options{
		AWSEndpoint: func(service, region string) string {
			if service != "ecr" || region != "eu-west-1" {
				t.Errorf("endpoint of %s in %s", service, region)
			}
			return api.URL + "/"
		},
		Now: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
	})
	tg := f.target("ecr", "lablup")
	tg.ServerSettings = settingsOf(t, `{"region":"eu-west-1"}`)
	tg.Credential = registryclient.Credential{Kind: registryclient.KindAWSKey, AccessKeyID: "AKID", SecretAccessKey: "SECRET"}
	page, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || page.Stop != nil || len(page.Images) != 2 {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	if page.Images[0].Repository != "python" || page.Images[1].Repository != "team/tool" {
		t.Errorf("images = %+v", page.Images)
	}
	tg.Credential.AccessKeyID = "WRONG"
	page, err = c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopAuth {
		t.Fatalf("wrong keys: page = %+v, err = %v", page, err)
	}
	tg.Credential = registryclient.Credential{}
	page, err = c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopAuth {
		t.Fatalf("no keys: page = %+v, err = %v", page, err)
	}
}

func TestECRReachListsTheFirstSegmentOfTheRepositories(t *testing.T) {
	e := &ecrAPI{t: t, region: "us-east-1"}
	api := httptest.NewServer(http.HandlerFunc(e.serve))
	t.Cleanup(api.Close)
	c := newClient(containerregistryservice.Options{AWSEndpoint: func(string, string) string { return api.URL }})
	tg := registryclient.Target{Type: "ecr", URL: "https://1.dkr.ecr.us-east-1.amazonaws.com", SSLVerify: true,
		Credential: registryclient.Credential{Kind: registryclient.KindAWSKey, AccessKeyID: "AKID", SecretAccessKey: "SECRET"}}
	got, ok, err := c.Reach(t.Context(), tg)
	if err != nil || !ok || strings.Join(got, ",") != "lablup,other" {
		t.Fatalf("reach = %v, err = %v", got, err)
	}
	tg.Credential.AccessKeyID = "BAD"
	if _, ok, err := c.Reach(t.Context(), tg); err != nil || ok {
		t.Fatalf("bad keys: ok = %v, err = %v", ok, err)
	}
}

func TestECRPublicScanKeepsTheRepositoriesOfTheAlias(t *testing.T) {
	f := newV2Fake(t, "")
	f.addImage("myalias/python", "1", "amd64", nil)
	var target string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target = r.Header.Get("X-Amz-Target")
		if !strings.Contains(r.Header.Get("Authorization"), "/us-east-1/ecr-public/aws4_request") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"repositories": []map[string]string{
			{"repositoryName": "python", "repositoryUri": "public.ecr.aws/myalias/python"},
			{"repositoryName": "x", "repositoryUri": "public.ecr.aws/other/x"},
		}})
	}))
	t.Cleanup(api.Close)
	c := newClient(containerregistryservice.Options{AWSEndpoint: func(string, string) string { return api.URL }})
	tg := f.target("ecr-public", "myalias")
	tg.Credential = registryclient.Credential{Kind: registryclient.KindAWSKey, AccessKeyID: "AKID", SecretAccessKey: "SECRET"}
	page, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || len(page.Images) != 1 || page.Images[0].Repository != "python" {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	if target != "SpencerFrontendService.DescribeRepositories" {
		t.Errorf("target = %s", target)
	}
	got, ok, err := c.Reach(t.Context(), tg)
	if err != nil || !ok || strings.Join(got, ",") != "myalias,other" {
		t.Fatalf("reach = %v, err = %v", got, err)
	}
}

func TestOCPAndDockerReachListTheFirstSegmentOfTheCatalog(t *testing.T) {
	f := newV2Fake(t, basicHeaderOf("u", "p"))
	f.addImage("a/x", "1", "amd64", nil)
	f.addImage("a/y", "1", "amd64", nil)
	f.addImage("b/z", "1", "amd64", nil)
	c := newClient(registryOptions())
	for _, typ := range []string{"docker", "ocp"} {
		tg := f.target(typ, "")
		tg.Credential = basic("u", "p")
		got, ok, err := c.Reach(t.Context(), tg)
		if err != nil || !ok || strings.Join(got, ",") != "a,b" {
			t.Fatalf("%s reach = %v, err = %v", typ, got, err)
		}
		page, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target(typ, "a"), Cursor: ""})
		if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopAuth {
			t.Fatalf("%s without a login: page = %+v, err = %v", typ, page, err)
		}
		tg.Credential = basic("u", "wrong")
		if _, ok, err := c.Reach(t.Context(), tg); err != nil || ok {
			t.Fatalf("%s wrong login: ok = %v, err = %v", typ, ok, err)
		}
	}
}

func TestUnconfiguredAndUnknownTypesFailTheCalls(t *testing.T) {
	c := newClient(registryOptions())
	if _, _, err := c.Reach(t.Context(), registryclient.Target{Type: "local", URL: "http://x"}); err == nil {
		t.Fatal("local type reached")
	}
	var u registryclient.Unconfigured
	if _, _, err := u.Reach(t.Context(), registryclient.Target{}); !errors.Is(err, registryclient.ErrUnconfigured) {
		t.Fatalf("unconfigured reach: %v", err)
	}
	if err := u.DeleteTag(t.Context(), registryclient.Target{}, "a", "b"); !errors.Is(err, registryclient.ErrUnconfigured) {
		t.Fatalf("unconfigured delete: %v", err)
	}
}

func TestReachFailsWhenTheListIsTooLongOrTheCatalogIsMissing(t *testing.T) {
	c := newClient(registryOptions())
	t.Run("a catalog with more pages than the call reads", func(t *testing.T) {
		f := newV2Fake(t, "")
		f.pageSize = 1
		for i := range 25 {
			f.addImage(fmt.Sprintf("ns%02d/x", i), "1", "amd64", nil)
		}
		if got, ok, err := c.Reach(t.Context(), f.target("docker", "")); err == nil {
			t.Fatalf("reach = %v, %v: a part of the list replaced the whole", got, ok)
		}
	})
	t.Run("a registry with no catalog", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v2/" {
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		t.Cleanup(srv.Close)
		tg := registryclient.Target{Type: "docker", URL: srv.URL, SSLVerify: true}
		if got, ok, err := c.Reach(t.Context(), tg); err == nil {
			t.Fatalf("reach = %v, %v: a missing catalog reached nothing", got, ok)
		}
	})
}

func TestECRRegionThatIsNotARegionNameIsASettingsStop(t *testing.T) {
	c := newClient(containerregistryservice.Options{AWSEndpoint: func(string, string) string { return "http://127.0.0.1:1" }})
	tg := registryclient.Target{Type: "ecr", URL: "https://1.dkr.ecr.us-east-1.amazonaws.com", SSLVerify: true,
		Credential: registryclient.Credential{Kind: registryclient.KindAWSKey, AccessKeyID: "AKID", SecretAccessKey: "SECRET"}}
	for _, region := range []string{"evil.example.com/x", "US-EAST-1", "us east"} {
		tg.ServerSettings = settingsOf(t, `{"region":"`+region+`"}`)
		page, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
		if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopSettings {
			t.Errorf("region %q: page = %+v, err = %v", region, page, err)
		}
	}
}

func TestReachAndQuotaEndWithTheCallLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	o := registryOptions()
	o.CallLimit = 100 * time.Millisecond
	c := newClient(o)
	tg := registryclient.Target{Type: "harbor2", URL: srv.URL, SSLVerify: true, Namespace: "library"}
	if _, _, err := c.Reach(t.Context(), tg); err == nil {
		t.Error("a reach that never answers returned no error")
	}
	if _, err := c.Quota(t.Context(), tg); err == nil {
		t.Error("a quota read that never answers returned no error")
	}
}
