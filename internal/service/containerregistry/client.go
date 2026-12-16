package containerregistryservice

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

// The defaults of Options.
const (
	DefaultTimeout   = 30 * time.Second
	DefaultPageLimit = 5 * time.Minute
	DefaultCallLimit = 60 * time.Second
	DefaultGitHubAPI = "https://api.github.com"
	// maxListPages bounds the requests one page of a scan or one reach makes to the list of
	// repositories, so a registry whose list holds few matching names does not hold a call.
	maxListPages = 20
)

// Options are the settings of Client. The address of a registry is a column of its row, not an
// option.
type Options struct {
	// Timeout limits one HTTP call. Zero means DefaultTimeout.
	Timeout time.Duration
	// PageLimit is the time one ScanPage reads the tags of a page of repositories. A repository
	// the limit leaves unread is counted in Failed. Zero means DefaultPageLimit.
	PageLimit time.Duration
	// CallLimit is the time of the whole of one Reach, quota or tag delete call. Zero means
	// DefaultCallLimit.
	CallLimit time.Duration
	// GitHubAPI is the address of the GitHub API that lists the packages of an owner. Empty
	// means DefaultGitHubAPI.
	GitHubAPI string
	// AWSEndpoint returns the address of the API of an AWS service (`ecr`, `ecr-public`) in a
	// region. Nil means the public endpoint of the service.
	AWSEndpoint func(service, region string) string
	// Now is the clock the AWS signature takes the time from. Nil means time.Now.
	Now func() time.Time
}

// Client is the registryclient.Client of the registries of the types docker, harbor, harbor2,
// github, gitlab, ecr, ecr-public and ocp, over HTTP. The type local is read from the Docker
// daemon of the host, and no call reaches it. Build it with New.
type Client struct {
	o          Options
	verified   *http.Client
	unverified *http.Client
}

// New returns the Client.
func New(o Options) *Client {
	if o.Timeout == 0 {
		o.Timeout = DefaultTimeout
	}
	if o.PageLimit == 0 {
		o.PageLimit = DefaultPageLimit
	}
	if o.CallLimit == 0 {
		o.CallLimit = DefaultCallLimit
	}
	if o.GitHubAPI == "" {
		o.GitHubAPI = DefaultGitHubAPI
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Client{o: o, verified: newHTTPClient(o, true), unverified: newHTTPClient(o, false)}
}

// typeOps are the calls of one type of server that differ from the others.
type typeOps struct {
	// list returns one page of the repositories of the namespace after cursor.
	list func(ctx context.Context, k *call, cursor string) (repoPage, error)
	// reach returns the namespaces the login reaches.
	reach func(ctx context.Context, k *call) ([]string, error)
	// login returns the headers of the requests of the registry API for the scope.
	login func(ctx context.Context, k *call, scope string) (http.Header, error)
}

// repoPage is one page of the repositories of a namespace: the names below the namespace and
// the cursor of the next page, empty after the last.
type repoPage struct {
	names []string
	next  string
}

func opsOf(typ string) (typeOps, bool) {
	switch typ {
	case "docker", "ocp":
		return typeOps{list: listCatalog, reach: reachCatalog, login: loginBasic}, true
	case "harbor":
		return typeOps{list: listHarborV1, reach: reachHarborV1, login: loginBasic}, true
	case "harbor2":
		return typeOps{list: listHarborV2, reach: reachHarborV2, login: loginBasic}, true
	case "github":
		return typeOps{list: listGitHub, reach: reachGitHub, login: loginBasic}, true
	case "gitlab":
		return typeOps{list: listGitLab, reach: reachGitLab, login: loginBasic}, true
	case "ecr":
		return typeOps{list: listECR, reach: reachECR, login: loginECR}, true
	case "ecr-public":
		return typeOps{list: listECRPublic, reach: reachECRPublic, login: loginAnonymous}, true
	}
	return typeOps{}, false
}

func loginBasic(ctx context.Context, k *call, scope string) (http.Header, error) {
	return k.login(ctx, basicHeader(k.t.Credential), scope)
}

func loginAnonymous(ctx context.Context, k *call, scope string) (http.Header, error) {
	return k.login(ctx, nil, scope)
}

// stopOf returns the Stop of an error that no attempt overcomes, and nil for any other.
func stopOf(err error) *registryclient.Stop {
	if se, ok := err.(*settingsError); ok {
		return &registryclient.Stop{Code: registryclient.StopSettings, Message: se.msg}
	}
	if isRefused(err) {
		return &registryclient.Stop{Code: registryclient.StopAuth, Message: err.Error()}
	}
	return nil
}

// prepared is the call of a target and the calls of its type.
type prepared struct {
	k   *call
	ops typeOps
}

// prepare returns the call and the calls of the type of the target.
func (c *Client) prepare(t registryclient.Target) (prepared, error) {
	ops, ok := opsOf(t.Type)
	if !ok {
		return prepared{}, invalidSettings(fmt.Sprintf("the registry type %q has no registry client", t.Type))
	}
	k, err := c.newCall(t)
	if err != nil {
		return prepared{}, err
	}
	return prepared{k: k, ops: ops}, nil
}

// ScanPage reads one page of a scan: a page of the repositories of the namespace with all the
// tags of each, or the one tag of Reference. A refusal of the login and a setting that makes
// the call impossible stop the scan; a tag that fails is counted in Failed and the others of
// the page are written.
func (c *Client) ScanPage(ctx context.Context, req registryclient.ScanRequest) (registryclient.Page, error) {
	p, err := c.prepare(req.Target)
	if err != nil {
		return c.pageOf(err)
	}
	var page registryclient.Page
	if req.Reference != "" {
		page, err = p.scanReference(ctx, req.Reference)
	} else {
		page, err = p.scanNamespace(ctx, req.Cursor)
	}
	if err != nil {
		return c.pageOf(err)
	}
	return page, nil
}

// pageOf turns a failed call into a page that stops the scan, or the error of a transient
// failure.
func (c *Client) pageOf(err error) (registryclient.Page, error) {
	if stop := stopOf(err); stop != nil {
		return registryclient.Page{Stop: stop}, nil
	}
	return registryclient.Page{}, err
}

// dockerHubSuffix is the host suffix of Docker Hub.
const dockerHubSuffix = ".docker.io"

func (p prepared) scanNamespace(parent context.Context, cursor string) (registryclient.Page, error) {
	k := p.k
	ctx, cancel := context.WithTimeout(parent, k.c.o.PageLimit)
	defer cancel()
	if k.t.Type == "docker" && strings.HasSuffix(k.base.Hostname(), dockerHubSuffix) {
		return registryclient.Page{}, invalidSettings("a whole Docker Hub account is not scanned: its API rate limit is too low")
	}
	listCursor, start := splitCursor(cursor)
	list, err := p.ops.list(ctx, k, listCursor)
	if err != nil {
		return registryclient.Page{}, err
	}
	page := registryclient.Page{Next: list.next}
	for i := min(start, len(list.names)); i < len(list.names); i++ {
		if err := parent.Err(); err != nil {
			return registryclient.Page{}, err
		}
		res, failed := p.scanRepository(ctx, list.names[i])
		if ctx.Err() != nil && i > start {
			page.Next = joinCursor(listCursor, i)
			break
		}
		page.Images = append(page.Images, res.images...)
		page.Skipped += res.skipped
		page.Failed += failed
		if ctx.Err() != nil {
			page.Failed = max(page.Failed, 1)
			if i+1 < len(list.names) {
				page.Next = joinCursor(listCursor, i+1)
			}
			break
		}
	}
	if err := parent.Err(); err != nil {
		return registryclient.Page{}, err
	}
	sort.SliceStable(page.Images, func(i, j int) bool {
		a, b := page.Images[i], page.Images[j]
		if a.Repository != b.Repository {
			return a.Repository < b.Repository
		}
		if a.Tag != b.Tag {
			return a.Tag < b.Tag
		}
		return a.Architecture < b.Architecture
	})
	return page, nil
}

// cursorSep separates the cursor of the list of a type from the index of the repository in the
// page it returned.
const cursorSep = "#"

// splitCursor returns the cursor of the list and the index of the first repository to read.
func splitCursor(cursor string) (string, int) {
	i := strings.LastIndex(cursor, cursorSep)
	if i < 0 {
		return cursor, 0
	}
	n, err := strconv.Atoi(cursor[i+1:])
	if err != nil || n < 0 {
		return cursor, 0
	}
	return cursor[:i], n
}

func joinCursor(listCursor string, index int) string {
	return listCursor + cursorSep + strconv.Itoa(index)
}

// imagePath is the repository below the namespace as the path in the registry.
func imagePath(namespace, repository string) string {
	return path.Join(namespace, repository)
}

// scanRepository reads every tag of the repository. A failure to list the tags counts as one
// failed read, and so does each tag that fails.
func (p prepared) scanRepository(ctx context.Context, repository string) (tagResult, int) {
	k := p.k
	image := imagePath(k.t.Namespace, repository)
	auth, err := p.ops.login(ctx, k, "repository:"+image+":pull")
	if err != nil {
		return tagResult{}, 1
	}
	tags, err := k.tags(ctx, auth, image)
	if err != nil {
		return tagResult{}, 1
	}
	var (
		total  tagResult
		failed int
	)
	for _, tag := range tags {
		res, err := k.readTag(ctx, auth, tagRef{image: image, repository: repository, tag: tag})
		if err != nil {
			failed++
			continue
		}
		total.images = append(total.images, res.images...)
		total.skipped += res.skipped
	}
	return total, failed
}

// scanReference reads the one tag of `<repository>:<tag>`.
func (p prepared) scanReference(ctx context.Context, reference string) (registryclient.Page, error) {
	k := p.k
	i := strings.LastIndex(reference, ":")
	if i < 0 || i == len(reference)-1 {
		return registryclient.Page{}, invalidSettings(fmt.Sprintf("the reference %q has no tag", reference))
	}
	repository, tag := reference[:i], reference[i+1:]
	image := imagePath(k.t.Namespace, repository)
	auth, err := p.ops.login(ctx, k, "repository:"+image+":pull")
	if err != nil {
		return registryclient.Page{}, err
	}
	res, err := k.readTag(ctx, auth, tagRef{image: image, repository: repository, tag: tag})
	if err != nil {
		if isRefused(err) {
			return registryclient.Page{}, err
		}
		return registryclient.Page{Failed: 1}, nil
	}
	return registryclient.Page{Images: res.images, Skipped: res.skipped}, nil
}

// Reach returns the names of the namespaces the login of the target reaches. The second result
// is false when the registry refuses the login.
func (c *Client) Reach(parent context.Context, t registryclient.Target) ([]string, bool, error) {
	ctx, cancel := context.WithTimeout(parent, c.o.CallLimit)
	defer cancel()
	p, err := c.prepare(t)
	if err != nil {
		return nil, false, err
	}
	names, err := p.ops.reach(ctx, p.k)
	if isRefused(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return uniqueSorted(names), true, nil
}

func uniqueSorted(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// settingOf reads a string key of the settings of a server or a namespace.
func settingOf(s entityext.Settings, key string) string {
	m, err := entityext.DecodeSettings[map[string]json.RawMessage](s)
	if err != nil {
		return ""
	}
	var v string
	if json.Unmarshal(m[key], &v) != nil {
		return ""
	}
	return v
}

// below returns the part of a repository path below the namespace, and false for a repository
// outside it.
func below(namespace, repo string) (string, bool) {
	switch {
	case repo == namespace:
		return "", true
	case strings.HasPrefix(repo, namespace+"/"):
		return strings.TrimPrefix(repo, namespace+"/"), true
	}
	return "", false
}

// lastParam is the `last` parameter of an address, the cursor of the catalog of a registry.
func lastParam(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Query().Get("last")
}
