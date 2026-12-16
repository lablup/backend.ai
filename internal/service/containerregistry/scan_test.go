package containerregistryservice_test

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

func basicHeaderOf(user, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}

func TestScanPageReadsTheTagsOfTheCatalogRepositoriesOfTheNamespace(t *testing.T) {
	f := newV2Fake(t, basicHeaderOf("u", "p"))
	labels := map[string]string{"ai.backend.kernelspec": "1"}
	digest := f.addImage("lablup/python", "3.9", "amd64", labels)
	f.addImage("lablup/python", "3.9-arm64", "", nil)
	f.addIndex("lablup/tensorflow", "2.0", indexTypes{mediaList, mediaManifest}, "amd64", "arm64")
	f.addImage("other/python", "1", "amd64", nil)
	f.addImage("lablup-x/python", "1", "amd64", nil)

	tg := f.target("docker", "lablup")
	tg.Credential = basic("u", "p")
	page, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil {
		t.Fatal(err)
	}
	if page.Stop != nil || page.Next != "" || page.Failed != 0 {
		t.Fatalf("page = %+v", page)
	}
	type key struct{ repo, tag, arch string }
	got := map[key]registryclient.Image{}
	for _, img := range page.Images {
		got[key{img.Repository, img.Tag, img.Architecture}] = img
	}
	want := []key{{"python", "3.9", "x86_64"}, {"python", "3.9-arm64", "aarch64"}, {"tensorflow", "2.0", "x86_64"}, {"tensorflow", "2.0", "aarch64"}}
	if len(got) != len(want) || len(page.Images) != len(want) {
		t.Fatalf("images = %+v", page.Images)
	}
	for _, k := range want {
		if _, ok := got[k]; !ok {
			t.Errorf("no image %+v in %+v", k, page.Images)
		}
	}
	img := got[key{"python", "3.9", "x86_64"}]
	if img.ConfigDigest != digest || img.SizeBytes <= 150 || img.Labels["ai.backend.kernelspec"] != "1" {
		t.Errorf("image = %+v", img)
	}
	if page.Skipped != 0 {
		t.Errorf("skipped = %d", page.Skipped)
	}
}

func TestScanPageReadsOCIManifestsAndIndexes(t *testing.T) {
	f := newV2Fake(t, "")
	f.addIndex("ns/oci", "1", indexTypes{mediaOCIIndex, mediaOCIMan}, "amd64")
	page, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target("docker", "ns")})
	if err != nil || page.Stop != nil {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	if len(page.Images) != 1 || page.Images[0].Architecture != "x86_64" || page.Images[0].Repository != "oci" {
		t.Fatalf("images = %+v", page.Images)
	}
}

func TestScanPageMovesByTheCursorOfTheCatalog(t *testing.T) {
	f := newV2Fake(t, "")
	f.pageSize = 2
	for _, r := range []string{"ns/a", "ns/b", "ns/c"} {
		f.addImage(r, "1", "amd64", nil)
	}
	c := newClient(registryOptions())
	first, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target("docker", "ns")})
	if err != nil || len(first.Images) != 2 || first.Next == "" {
		t.Fatalf("first = %+v, err = %v", first, err)
	}
	second, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target("docker", "ns"), Cursor: first.Next})
	if err != nil || len(second.Images) != 1 || second.Images[0].Repository != "c" || second.Next != "" {
		t.Fatalf("second = %+v, err = %v", second, err)
	}
}

func TestScanPageReadsTheOneTagOfAReference(t *testing.T) {
	f := newV2Fake(t, "")
	f.addImage("ns/python", "3.9", "amd64", nil)
	f.addImage("ns/python", "3.10", "amd64", nil)
	c := newClient(registryOptions())
	page, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target("docker", "ns"), Reference: "python:3.10"})
	if err != nil || page.Next != "" || len(page.Images) != 1 || page.Images[0].Tag != "3.10" {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	missing, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target("docker", "ns"), Reference: "python:none"})
	if err != nil || len(missing.Images) != 0 || missing.Skipped != 1 {
		t.Fatalf("missing = %+v, err = %v", missing, err)
	}
	bad, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target("docker", "ns"), Reference: "python"})
	if err != nil || bad.Stop == nil || bad.Stop.Code != registryclient.StopSettings {
		t.Fatalf("bad = %+v, err = %v", bad, err)
	}
}

func TestScanPageStopsOnAWrongLogin(t *testing.T) {
	f := newV2Fake(t, basicHeaderOf("u", "p"))
	f.addImage("ns/python", "1", "amd64", nil)
	tg := f.target("docker", "ns")
	tg.Credential = basic("u", "wrong")
	page, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil {
		t.Fatal(err)
	}
	if page.Stop == nil || page.Stop.Code != registryclient.StopAuth {
		t.Fatalf("page = %+v", page)
	}
	if strings.Contains(page.Stop.Message, "wrong") {
		t.Errorf("the message holds the secret: %s", page.Stop.Message)
	}
}

func TestScanPageCountsATagThatFails(t *testing.T) {
	f := newV2Fake(t, "")
	f.addImage("ns/python", "ok", "amd64", nil)
	f.addBroken("ns/python", "broken")
	page, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target("docker", "ns")})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Images) != 1 || page.Failed != 1 {
		t.Fatalf("page = %+v", page)
	}
}

func TestScanPageReturnsATransientFailureOfTheCatalog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/" {
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	tg := registryclient.Target{Type: "docker", URL: srv.URL, SSLVerify: true, Namespace: "ns"}
	_, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err == nil {
		t.Fatal("a failed catalog was no error")
	}
}

func TestScanPageStopsOnAnUnknownTypeAndOnTheAddressOfNoRegistry(t *testing.T) {
	c := newClient(registryOptions())
	page, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: registryclient.Target{Type: "local", URL: "http://x", Namespace: ""}})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopSettings {
		t.Fatalf("local = %+v, err = %v", page, err)
	}
	page, err = c.ScanPage(t.Context(), registryclient.ScanRequest{Target: registryclient.Target{Type: "docker", URL: "ftp://x", Namespace: "n"}})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopSettings {
		t.Fatalf("ftp = %+v, err = %v", page, err)
	}
	notV2 := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(notV2.Close)
	page, err = c.ScanPage(t.Context(), registryclient.ScanRequest{Target: registryclient.Target{Type: "docker", URL: notV2.URL, Namespace: "n"}})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopSettings {
		t.Fatalf("not v2 = %+v, err = %v", page, err)
	}
	hub := registryclient.Target{Type: "docker", URL: "https://registry-1.docker.io", Namespace: "n"}
	page, err = c.ScanPage(t.Context(), registryclient.ScanRequest{Target: hub})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopSettings {
		t.Fatalf("docker hub = %+v, err = %v", page, err)
	}
}

func TestLoginTakesATokenFromTheRealmTheRegistryNames(t *testing.T) {
	var tokenQuery string
	var f *v2Fake
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != basicHeaderOf("u", "p") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		tokenQuery = r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "tok"})
	}))
	t.Cleanup(tokenSrv.Close)
	f = newV2Fake(t, "Bearer tok")
	f.addImage("ns/python", "1", "amd64", nil)
	// The registry answers the ping with the challenge of the token service.
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/" && r.Header.Get("Authorization") != "Bearer tok" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+tokenSrv.URL+`/token",service="reg"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)

	tg := registryclient.Target{Type: "docker", URL: front.URL, SSLVerify: true, Namespace: "ns", Credential: basic("u", "p")}
	page, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || page.Stop != nil || len(page.Images) != 1 {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	if !strings.Contains(tokenQuery, "service=reg") || !strings.Contains(tokenQuery, "scope=") {
		t.Errorf("token query = %q", tokenQuery)
	}

	tg.Credential = basic("u", "wrong")
	page, err = newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopAuth {
		t.Fatalf("wrong login: page = %+v, err = %v", page, err)
	}
}

func TestACredentialNeverShowsItsSecret(t *testing.T) {
	c := basic("u", "s3cret")
	for _, s := range []string{c.String(), c.GoString()} {
		if strings.Contains(s, "s3cret") {
			t.Errorf("%q shows the secret", s)
		}
	}
	raw, err := json.Marshal(registryclient.Target{Credential: c})
	if err != nil || strings.Contains(string(raw), "s3cret") {
		t.Errorf("json %s shows the secret (%v)", raw, err)
	}
	var logged strings.Builder
	slog.New(slog.NewTextHandler(&logged, nil)).Info("login", "credential", c)
	if strings.Contains(logged.String(), "s3cret") {
		t.Errorf("log %q shows the secret", logged.String())
	}
	tg := registryclient.Target{Credential: c}
	if out := strings.TrimSpace(sprint(tg)); strings.Contains(out, "s3cret") {
		t.Errorf("%s shows the secret", out)
	}
}

// The delay of a tag list and the limit of a page are far apart (500 ms against 1.25 s), so the
// third repository ends after the limit and the second before it, with a slow runner too.
func TestScanPageContinuesFromTheRepositoryTheTimeLimitStopsAt(t *testing.T) {
	f := newV2Fake(t, "")
	f.tagDelay = 500 * time.Millisecond
	f.addImage("ns/a", "1", "amd64", nil)
	f.addImage("ns/b", "1", "amd64", nil)
	f.addImage("ns/c", "1", "amd64", nil)
	o := registryOptions()
	o.PageLimit = 1250 * time.Millisecond
	c := newClient(o)
	tg := f.target("docker", "ns")
	first, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil {
		t.Fatal(err)
	}
	if first.Stop != nil || first.Failed != 0 || len(first.Images) != 2 || first.Next != "#2" {
		t.Fatalf("first page = %+v", first)
	}
	second, err := c.ScanPage(t.Context(), registryclient.ScanRequest{Target: tg, Cursor: first.Next})
	if err != nil {
		t.Fatal(err)
	}
	if second.Failed != 0 || len(second.Images) != 1 || second.Images[0].Repository != "c" || second.Next != "" {
		t.Fatalf("second page = %+v", second)
	}
}

func TestScanPageCountsARepositoryThatTakesLongerThanTheLimitAsFailed(t *testing.T) {
	f := newV2Fake(t, "")
	f.tagDelay = time.Second
	f.addImage("ns/a", "1", "amd64", nil)
	f.addImage("ns/b", "1", "amd64", nil)
	o := registryOptions()
	o.PageLimit = 250 * time.Millisecond
	page, err := newClient(o).ScanPage(t.Context(), registryclient.ScanRequest{Target: f.target("docker", "ns")})
	if err != nil {
		t.Fatal(err)
	}
	if page.Stop != nil || page.Failed < 1 || len(page.Images) != 0 || page.Next != "#1" {
		t.Fatalf("page = %+v", page)
	}
}

func TestACallDoesNotFollowARedirectFromHTTPSToHTTP(t *testing.T) {
	var plainHits int
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { plainHits++ }))
	t.Cleanup(plain.Close)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(secure.Close)
	tg := registryclient.Target{Type: "docker", URL: secure.URL, SSLVerify: false, Namespace: "ns", Credential: basic("u", "p")}
	if _, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: tg}); err == nil {
		t.Fatal("a redirect to http was followed")
	}
	if plainHits != 0 {
		t.Errorf("the http server got %d requests", plainHits)
	}
}

func TestTheLoginIsNotSentToAnHTTPTokenService(t *testing.T) {
	var tokenHits int
	token := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { tokenHits++ }))
	t.Cleanup(token.Close)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="`+token.URL+`/token",service="reg"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(secure.Close)
	tg := registryclient.Target{Type: "docker", URL: secure.URL, SSLVerify: false, Namespace: "ns", Credential: basic("u", "p")}
	page, err := newClient(registryOptions()).ScanPage(t.Context(), registryclient.ScanRequest{Target: tg})
	if err != nil || page.Stop == nil || page.Stop.Code != registryclient.StopSettings {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
	if tokenHits != 0 {
		t.Errorf("the http token service got %d requests", tokenHits)
	}
}
