package containerregistryservice

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

// The media types of the manifests a registry holds.
const (
	mediaDockerManifest     = "application/vnd.docker.distribution.manifest.v2+json"
	mediaDockerManifestList = "application/vnd.docker.distribution.manifest.list.v2+json"
	mediaOCIManifest        = "application/vnd.oci.image.manifest.v1+json"
	mediaOCIIndex           = "application/vnd.oci.image.index.v1+json"
)

// tagPageSize is the number of tags one request of the tag list asks for.
const tagPageSize = "100"

// maxCommandBytes bounds the ENTRYPOINT and the CMD kept of an image, each counted as its
// arguments and one byte after each.
const maxCommandBytes = 64 << 10

// maxTagPages bounds the pages of the tag list of one repository.
const maxTagPages = 100

// realmOf and serviceOf read the realm and the service of the Bearer challenge of a registry.
func realmOf(challenge string) string { return challengeParam(challenge, "realm") }

func serviceOf(challenge string) string { return challengeParam(challenge, "service") }

func challengeParam(challenge, name string) string {
	_, rest, ok := strings.Cut(challenge, name+`="`)
	if !ok {
		return ""
	}
	value, _, _ := strings.Cut(rest, `"`)
	return value
}

// archName is the name of an architecture the images use instead of the name of the registries.
func archName(a string) string {
	switch a {
	case "arm64":
		return "aarch64"
	case "amd64", "x64":
		return "x86_64"
	case "x32", "i686":
		return "x86"
	}
	return a
}

// archOfTag is the architecture of a single-architecture image whose config names none.
func archOfTag(tag string) string {
	if strings.HasSuffix(tag, "-arm64") || strings.HasSuffix(tag, "-aarch64") {
		return "aarch64"
	}
	return "x86_64"
}

// pingResult is the answer of a registry to the check of its API.
type pingResult struct {
	status    int
	challenge string
}

// ping asks the registry for its API v2 root.
func (k *call) ping(ctx context.Context, header http.Header) (pingResult, error) {
	target := k.resolve("/v2/", nil)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return pingResult{}, err
	}
	for name, vals := range header {
		req.Header[name] = vals
	}
	resp, err := k.hc.Do(req)
	if err != nil {
		return pingResult{}, fmt.Errorf("GET %s: %w", redactURL(req.URL), err)
	}
	defer func() { _ = resp.Body.Close() }()
	return pingResult{status: resp.StatusCode, challenge: resp.Header.Get("WWW-Authenticate")}, nil
}

// login authorizes to the registry for the scope and returns the headers of the requests that
// follow. A registry that takes the basic login alone gets it on every request; a registry
// that has a token service gets a bearer token from it.
func (k *call) login(ctx context.Context, header http.Header, scope string) (http.Header, error) {
	p, err := k.ping(ctx, header)
	if err != nil {
		return nil, err
	}
	switch p.status {
	case http.StatusOK:
		return header, nil
	case http.StatusNotFound:
		return nil, invalidSettings("the address is not a registry that serves the API v2")
	case http.StatusBadRequest, http.StatusUnauthorized:
	default:
		return nil, &StatusError{Method: http.MethodGet, URL: k.resolve("/v2/", nil), Status: p.status}
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(p.challenge)), "basic") {
		return nil, refused("the registry refused the basic login")
	}
	realm, service := k.resolve("/token", nil), "registry"
	if v := realmOf(p.challenge); v != "" {
		realm = v
	}
	if v := serviceOf(p.challenge); v != "" {
		service = v
	}
	q := url.Values{"scope": {scope}, "offline_token": {"true"}, "client_id": {"docker"}, "service": {service}}
	target, err := withQuery(realm, q)
	if err != nil {
		return nil, err
	}
	if header.Get("Authorization") != "" && k.base.Scheme == "https" && strings.HasPrefix(strings.ToLower(target), "http://") {
		return nil, invalidSettings("the token service of an https registry is an http address: the login is not sent")
	}
	type tokenAnswer struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	tok, err := getJSON[tokenAnswer](ctx, k, target, header)
	if err != nil {
		if isRefused(err) || isNotFound(err) {
			return nil, refused("the token service refused the login")
		}
		return nil, err
	}
	if tok.Token == "" {
		tok.Token = tok.AccessToken
	}
	if tok.Token == "" {
		return nil, refused("the token service answered no token")
	}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+tok.Token)
	return h, nil
}

func withQuery(rawURL string, q url.Values) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("the address of the token service: %w", err)
	}
	merged := u.Query()
	for name, vals := range q {
		merged[name] = vals
	}
	u.RawQuery = merged.Encode()
	return u.String(), nil
}

type tagList struct {
	Tags []string `json:"tags"`
}

// tags lists every tag of the image.
func (k *call) tags(ctx context.Context, auth http.Header, image string) ([]string, error) {
	var out []string
	target := k.resolve("/v2/"+image+"/tags/list", url.Values{"n": {tagPageSize}})
	for range maxTagPages {
		got, err := getReply[tagList](ctx, k, target, auth)
		if err != nil {
			if isNotFound(err) {
				return out, nil
			}
			return nil, err
		}
		out = append(out, got.body.Tags...)
		next, ok := k.nextLink(got.header)
		if !ok || len(got.body.Tags) == 0 {
			return out, nil
		}
		target = next
	}
	return out, nil
}

// manifest is the part of a manifest, a manifest list and an index the scan reads.
type manifest struct {
	MediaType string `json:"mediaType"`
	Config    struct {
		Digest string `json:"digest"`
		Size   int64  `json:"size"`
	} `json:"config"`
	Layers []struct {
		Size int64 `json:"size"`
	} `json:"layers"`
	Manifests []struct {
		Digest      string            `json:"digest"`
		Annotations map[string]string `json:"annotations"`
		Platform    struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
		} `json:"platform"`
	} `json:"manifests"`
}

// imageConfig is the part of the config blob of an image the scan reads.
type imageConfig struct {
	Architecture string `json:"architecture"`
	Config       struct {
		Labels     map[string]string `json:"Labels"`
		Entrypoint json.RawMessage   `json:"Entrypoint"`
		Cmd        json.RawMessage   `json:"Cmd"`
	} `json:"config"`
	ContainerConfig struct {
		Labels map[string]string `json:"Labels"`
	} `json:"container_config"`
}

func (c imageConfig) labels() map[string]string {
	switch {
	case len(c.Config.Labels) > 0:
		return c.Config.Labels
	case len(c.ContainerConfig.Labels) > 0:
		return c.ContainerConfig.Labels
	}
	return map[string]string{}
}

// commandOf reads the ENTRYPOINT or the CMD of a config, as written: the shell form is not
// taken apart. One the config leaves out or writes as null is empty. One that cannot be kept is
// nil, so it fails no scan: not a list of strings (a null element included), text that is not
// valid UTF-8, a NUL character (the database refuses it) or longer than maxCommandBytes.
func commandOf(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return []string{}
	}
	// encoding/json/v2 refuses invalid UTF-8, where encoding/json would replace it with U+FFFD.
	var args []*string
	if err := jsonv2.Unmarshal(raw, &args); err != nil {
		return nil
	}
	out := make([]string, 0, len(args))
	size := 0
	for _, a := range args {
		if a == nil {
			return nil
		}
		size += len(*a) + 1
		if strings.ContainsRune(*a, 0) || size > maxCommandBytes {
			return nil
		}
		out = append(out, *a)
	}
	return out
}

// tagResult is what the read of one tag found.
type tagResult struct {
	images  []registryclient.Image
	skipped int
}

func acceptManifests() string {
	return strings.Join([]string{mediaDockerManifestList, mediaDockerManifest, mediaOCIIndex, mediaOCIManifest}, ",")
}

// tagRef names one tag of a repository: the image is the path in the registry, the repository
// the part below the namespace. arch is the architecture an index names for the tag, empty for a
// manifest read by its tag.
type tagRef struct {
	image      string
	repository string
	tag        string
	arch       string
}

// getManifest reads the manifest of the reference (a tag or a digest) and returns it with its
// media type.
func (k *call) getManifest(ctx context.Context, auth http.Header, image, reference string) (manifest, error) {
	h := auth.Clone()
	if h == nil {
		h = http.Header{}
	}
	h.Set("Accept", acceptManifests())
	got, err := getReply[manifest](ctx, k, k.resolve("/v2/"+image+"/manifests/"+reference, nil), h)
	if err != nil {
		return manifest{}, err
	}
	m := got.body
	if ct, _, err := mime.ParseMediaType(got.header.Get("Content-Type")); err == nil && ct != "" && !strings.HasPrefix(ct, "text/") && ct != "application/json" {
		m.MediaType = ct
	}
	return m, nil
}

// readTag reads the images of one tag: one for each platform of an index. A tag the registry
// does not have is skipped.
func (k *call) readTag(ctx context.Context, auth http.Header, ref tagRef) (tagResult, error) {
	m, err := k.getManifest(ctx, auth, ref.image, ref.tag)
	if isNotFound(err) {
		return tagResult{skipped: 1}, nil
	}
	if err != nil {
		return tagResult{}, err
	}
	switch m.MediaType {
	case mediaDockerManifest, mediaOCIManifest:
		img, err := k.readImage(ctx, auth, ref, m)
		if err != nil {
			return tagResult{}, err
		}
		return tagResult{images: []registryclient.Image{img}}, nil
	case mediaDockerManifestList, mediaOCIIndex:
		return k.readIndex(ctx, auth, ref, m)
	}
	return tagResult{}, fmt.Errorf("the media type %q of %s:%s is not supported", m.MediaType, ref.image, ref.tag)
}

// readIndex reads the manifest of each platform of an index or a manifest list. A platform of
// no operating system or architecture and an attestation manifest are left out.
func (k *call) readIndex(ctx context.Context, auth http.Header, ref tagRef, idx manifest) (tagResult, error) {
	var res tagResult
	for _, e := range idx.Manifests {
		if idx.MediaType == mediaOCIIndex && len(e.Annotations) > 0 {
			continue
		}
		if e.Platform.OS == "unknown" || e.Platform.Architecture == "unknown" || e.Platform.Architecture == "" {
			continue
		}
		m, err := k.getManifest(ctx, auth, ref.image, e.Digest)
		if isNotFound(err) {
			res.skipped++
			continue
		}
		if err != nil {
			return tagResult{}, err
		}
		ref.arch = archName(e.Platform.Architecture)
		img, err := k.readImage(ctx, auth, ref, m)
		if err != nil {
			return tagResult{}, err
		}
		res.images = append(res.images, img)
	}
	if len(res.images) == 0 {
		res.skipped++
	}
	return res, nil
}

// readImage reads the config blob of an image manifest.
func (k *call) readImage(ctx context.Context, auth http.Header, ref tagRef, m manifest) (registryclient.Image, error) {
	if m.Config.Digest == "" {
		return registryclient.Image{}, fmt.Errorf("the manifest of %s:%s has no config", ref.image, ref.tag)
	}
	cfg, err := getJSON[imageConfig](ctx, k, k.resolve("/v2/"+ref.image+"/blobs/"+m.Config.Digest, nil), auth)
	if err != nil {
		return registryclient.Image{}, err
	}
	size := m.Config.Size
	for _, l := range m.Layers {
		size += l.Size
	}
	arch := ref.arch
	if arch == "" {
		arch = archOfTag(ref.tag)
		if cfg.Architecture != "" {
			arch = archName(cfg.Architecture)
		}
	}
	return registryclient.Image{
		Repository: ref.repository, Tag: ref.tag, Architecture: arch,
		ConfigDigest: m.Config.Digest, SizeBytes: size, Labels: cfg.labels(),
		Entrypoint: commandOf(cfg.Config.Entrypoint), Cmd: commandOf(cfg.Config.Cmd),
	}, nil
}
