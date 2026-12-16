package containerregistryservice_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	containerregistryservice "github.com/lablup/backend.ai/internal/service/containerregistry"
)

const (
	mediaManifest = "application/vnd.docker.distribution.manifest.v2+json"
	mediaList     = "application/vnd.docker.distribution.manifest.list.v2+json"
	mediaOCIIndex = "application/vnd.oci.image.index.v1+json"
	mediaOCIMan   = "application/vnd.oci.image.manifest.v1+json"
)

// v2Fake is a registry that serves the API v2: the catalog, the tag lists, the manifests and
// the blobs of the images added to it. Every request but the ping needs the header the auth
// function accepts.
type v2Fake struct {
	t   *testing.T
	srv *httptest.Server

	mu        sync.Mutex
	repos     map[string]map[string]bool
	manifests map[string]served
	blobs     map[string][]byte
	// accepts is the Authorization header the registry takes.
	accepts string
	// pageSize is the number of rows a catalog page and a tag page holds.
	pageSize int
	// tagDelay is how long a tag list takes to answer; tagDelays is it for one image.
	tagDelay  time.Duration
	tagDelays map[string]time.Duration
	// Requests are the paths served, in order.
	requests []string
}

type served struct {
	contentType string
	body        []byte
}

func newV2Fake(t *testing.T, accepts string) *v2Fake {
	t.Helper()
	f := &v2Fake{t: t, repos: map[string]map[string]bool{}, manifests: map[string]served{}, blobs: map[string][]byte{}, accepts: accepts, pageSize: 100}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (f *v2Fake) config(arch string, labels map[string]string) (string, []byte) {
	cfg := map[string]any{"architecture": arch, "config": map[string]any{"Labels": labels}}
	b, _ := json.Marshal(cfg)
	return digestOf(b), b
}

func (f *v2Fake) manifest(image, arch string, labels map[string]string, contentType string) (string, served) {
	d, blob := f.config(arch, labels)
	f.blobs[image+"@"+d] = blob
	m := map[string]any{
		"mediaType": contentType,
		"config":    map[string]any{"digest": d, "size": len(blob)},
		"layers":    []map[string]any{{"size": 100}, {"size": 50}},
	}
	b, _ := json.Marshal(m)
	return d, served{contentType: contentType, body: b}
}

// addImage adds a single-platform image under the tag and returns its config digest.
func (f *v2Fake) addImage(image, tag, arch string, labels map[string]string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s := f.manifest(image, arch, labels, mediaManifest)
	f.manifests[image+"@"+tag] = s
	f.tag(image, tag)
	return d
}

// indexTypes are the media types of a manifest list and of the images it holds.
type indexTypes struct{ list, image string }

// addIndex adds a manifest list under the tag with an image for each architecture.
func (f *v2Fake) addIndex(image, tag string, types indexTypes, archs ...string) {
	listType, imageType := types.list, types.image
	f.mu.Lock()
	defer f.mu.Unlock()
	var entries []map[string]any
	for _, a := range archs {
		_, s := f.manifest(image, a, nil, imageType)
		ref := digestOf(s.body)
		f.manifests[image+"@"+ref] = s
		entries = append(entries, map[string]any{"digest": ref, "platform": map[string]any{"os": "linux", "architecture": a}})
	}
	entries = append(entries, map[string]any{"digest": "sha256:none", "platform": map[string]any{"os": "unknown", "architecture": "unknown"}})
	b, _ := json.Marshal(map[string]any{"mediaType": listType, "manifests": entries})
	f.manifests[image+"@"+tag] = served{contentType: listType, body: b}
	f.tag(image, tag)
}

func (f *v2Fake) tag(image, tag string) {
	if f.repos[image] == nil {
		f.repos[image] = map[string]bool{}
	}
	f.repos[image][tag] = true
}

func (f *v2Fake) record(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, path)
}

// addBroken adds a tag whose manifest is of a type the client does not read.
func (f *v2Fake) addBroken(image, tag string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.manifests[image+"@"+tag] = served{contentType: "application/vnd.docker.distribution.manifest.v1+json", body: []byte(`{}`)}
	f.tag(image, tag)
}

func (f *v2Fake) serve(w http.ResponseWriter, r *http.Request) {
	f.record(r.URL.Path)
	p := r.URL.Path
	if p != "/v2/" && f.accepts != "" && r.Header.Get("Authorization") != f.accepts {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if p == "/v2/" {
		if f.accepts != "" && r.Header.Get("Authorization") != f.accepts {
			w.Header().Set("WWW-Authenticate", `Basic realm="registry"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case p == "/v2/_catalog":
		f.catalog(w, r)
	case strings.HasSuffix(p, "/tags/list"):
		image := strings.TrimSuffix(strings.TrimPrefix(p, "/v2/"), "/tags/list")
		f.tagList(w, r, image)
	case strings.Contains(p, "/manifests/"):
		image, ref, _ := strings.Cut(strings.TrimPrefix(p, "/v2/"), "/manifests/")
		s, ok := f.manifests[image+"@"+ref]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", s.contentType)
		_, _ = w.Write(s.body)
	case strings.Contains(p, "/blobs/"):
		image, ref, _ := strings.Cut(strings.TrimPrefix(p, "/v2/"), "/blobs/")
		b, ok := f.blobs[image+"@"+ref]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *v2Fake) catalog(w http.ResponseWriter, r *http.Request) {
	names := make([]string, 0, len(f.repos))
	for n := range f.repos {
		names = append(names, n)
	}
	sort.Strings(names)
	last := r.URL.Query().Get("last")
	if last != "" {
		i := sort.SearchStrings(names, last)
		for i < len(names) && names[i] <= last {
			i++
		}
		names = names[i:]
	}
	more := false
	if len(names) > f.pageSize {
		names, more = names[:f.pageSize], true
	}
	if more {
		w.Header().Set("Link", fmt.Sprintf(`</v2/_catalog?last=%s&n=%d>; rel="next"`, names[len(names)-1], f.pageSize))
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"repositories": names})
}

func (f *v2Fake) tagList(w http.ResponseWriter, r *http.Request, image string) {
	delay := f.tagDelay
	if d, ok := f.tagDelays[image]; ok {
		delay = d
	}
	time.Sleep(delay)
	var tags []string
	for t := range f.repos[image] {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	start := 0
	if s := r.URL.Query().Get("page"); s != "" {
		start, _ = strconv.Atoi(s)
	}
	end := min(start+f.pageSize, len(tags))
	if end < len(tags) {
		w.Header().Set("Link", fmt.Sprintf(`</v2/%s/tags/list?n=%d&page=%d>; rel="next"`, image, f.pageSize, end))
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"name": image, "tags": tags[start:end]})
}

func (f *v2Fake) target(typ, namespace string) registryclient.Target {
	return registryclient.Target{Type: typ, URL: f.srv.URL, SSLVerify: true, Namespace: namespace}
}

func emptySettings() entityext.Settings {
	s, err := entityext.NewSettings([]byte(`{}`))
	if err != nil {
		panic(err)
	}
	return s
}

func settingsOf(t *testing.T, raw string) entityext.Settings {
	t.Helper()
	s, err := entityext.NewSettings([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newClient(o containerregistryservice.Options) *containerregistryservice.Client {
	return containerregistryservice.New(o)
}

func basic(user, password string) registryclient.Credential {
	return registryclient.Credential{Kind: registryclient.KindBasic, Username: user, Secret: password}
}
