package containerregistryservice

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	// listPageSize is the number of rows one request of a list asks for.
	listPageSize = "100"
	// catalogPageSize is the number of repositories one request of the catalog asks for.
	catalogPageSize = "100"
)

type catalogPage struct {
	Repositories []string `json:"repositories"`
}

// catalogCursor is the cursor after the page of the catalog.
func (k *call) catalogCursor(h http.Header, page catalogPage) (string, bool) {
	next, more := k.nextLink(h)
	if !more || len(page.Repositories) == 0 {
		return "", false
	}
	if cursor := lastParam(next); cursor != "" {
		return cursor, true
	}
	return page.Repositories[len(page.Repositories)-1], true
}

func catalogQuery(cursor string) url.Values {
	q := url.Values{"n": {catalogPageSize}}
	if cursor != "" {
		q.Set("last", cursor)
	}
	return q
}

// listCatalog reads the catalog of a registry of the API v2 and keeps the repositories of the
// namespace. The cursor is the last repository of the page read.
func listCatalog(ctx context.Context, k *call, cursor string) (repoPage, error) {
	auth, err := loginBasic(ctx, k, "registry:catalog:*")
	if err != nil {
		return repoPage{}, err
	}
	var repos []string
	for range maxListPages {
		got, err := getReply[catalogPage](ctx, k, k.resolve("/v2/_catalog", catalogQuery(cursor)), auth)
		if isNotFound(err) {
			return repoPage{names: repos}, nil
		}
		if err != nil {
			return repoPage{}, err
		}
		page := got.body
		for _, r := range page.Repositories {
			if sub, ok := below(k.t.Namespace, r); ok {
				repos = append(repos, sub)
			}
		}
		next, more := k.catalogCursor(got.header, page)
		if !more {
			return repoPage{names: repos}, nil
		}
		cursor = next
		if len(repos) > 0 {
			return repoPage{names: repos, next: cursor}, nil
		}
	}
	return repoPage{names: repos, next: cursor}, nil
}

// reachCatalog returns the first path segment of every repository of the catalog.
func reachCatalog(ctx context.Context, k *call) ([]string, error) {
	auth, err := loginBasic(ctx, k, "registry:catalog:*")
	if err != nil {
		return nil, err
	}
	var names []string
	cursor := ""
	for range maxListPages {
		got, err := getReply[catalogPage](ctx, k, k.resolve("/v2/_catalog", catalogQuery(cursor)), auth)
		if isNotFound(err) {
			return nil, invalidSettings("the registry has no catalog to list the namespaces the login reaches")
		}
		if err != nil {
			return nil, err
		}
		page := got.body
		for _, r := range page.Repositories {
			first, _, _ := strings.Cut(r, "/")
			names = append(names, first)
		}
		next, more := k.catalogCursor(got.header, page)
		if !more {
			return names, nil
		}
		cursor = next
	}
	return nil, reachTooLarge("the catalog")
}

// reachTooLarge is the error of a list of a reach that has more pages than the call reads: a
// part of the list would replace the whole.
func reachTooLarge(what string) error {
	return fmt.Errorf("the login reaches more than %d pages of %s", maxListPages, what)
}

// pageNumber reads the cursor of a list that moves by page number: empty is the first page.
func pageNumber(cursor string) (int, error) {
	if cursor == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("the cursor %q of the scan is not a page number", cursor)
	}
	return n, nil
}

// listed is one page of a list of a JSON API and the cursor of the next page.
type listed[T any] struct {
	items T
	next  string
}

// apiPage reads one page of a list of a JSON API and returns the cursor of the next page,
// empty after the last.
func apiPage[T any](ctx context.Context, k *call, r request, page int) (listed[T], error) {
	got, err := getReply[T](ctx, k, r.target, r.header)
	if err != nil {
		return listed[T]{}, err
	}
	if _, more := k.nextLink(got.header); more {
		return listed[T]{items: got.body, next: strconv.Itoa(page + 1)}, nil
	}
	return listed[T]{items: got.body}, nil
}

type nameItem struct {
	Name string `json:"name"`
}

type pathItem struct {
	Path string `json:"path"`
}

// harborV2 is the address of the Harbor API v2.0 below the registry.
const (
	harborV2 = "/api/v2.0"
	harborV1 = "/api"
)

func namesBelow(namespace string, names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		if sub, ok := below(namespace, n); ok {
			out = append(out, sub)
		}
	}
	return out
}

func listHarborV2(ctx context.Context, k *call, cursor string) (repoPage, error) {
	page, err := pageNumber(cursor)
	if err != nil {
		return repoPage{}, err
	}
	q := url.Values{"page": {strconv.Itoa(page)}, "page_size": {listPageSize}}
	target, err := k.resolveEscaped(harborV2+"/projects/"+url.PathEscape(k.t.Namespace)+"/repositories", q)
	if err != nil {
		return repoPage{}, err
	}
	res, err := apiPage[[]nameItem](ctx, k, get(target, basicHeader(k.t.Credential)), page)
	if isNotFound(err) {
		return repoPage{}, invalidSettings(fmt.Sprintf("the Harbor project %q does not exist", k.t.Namespace))
	}
	if err != nil {
		return repoPage{}, err
	}
	names := make([]string, len(res.items))
	for i, it := range res.items {
		names[i] = it.Name
	}
	return repoPage{names: namesBelow(k.t.Namespace, names), next: res.next}, nil
}

func reachHarborV2(ctx context.Context, k *call) ([]string, error) {
	return reachProjects(ctx, k, harborV2+"/projects")
}

func reachHarborV1(ctx context.Context, k *call) ([]string, error) {
	return reachProjects(ctx, k, harborV1+"/projects")
}

// reachProjects lists the projects the login sees. A wrong login is refused by the server, so
// the list is also the check of the login.
func reachProjects(ctx context.Context, k *call, apiPath string) ([]string, error) {
	var names []string
	for page := 1; page <= maxListPages; page++ {
		q := url.Values{"page": {strconv.Itoa(page)}, "page_size": {listPageSize}}
		res, err := apiPage[[]nameItem](ctx, k, get(k.resolve(apiPath, q), basicHeader(k.t.Credential)), page)
		if err != nil {
			return nil, err
		}
		for _, it := range res.items {
			names = append(names, it.Name)
		}
		if res.next == "" {
			return names, nil
		}
	}
	return nil, reachTooLarge("the projects")
}

func listHarborV1(ctx context.Context, k *call, cursor string) (repoPage, error) {
	page, err := pageNumber(cursor)
	if err != nil {
		return repoPage{}, err
	}
	auth := basicHeader(k.t.Credential)
	type project struct {
		ID   int    `json:"project_id"`
		Name string `json:"name"`
	}
	projects, err := getJSON[[]project](ctx, k, k.resolve(harborV1+"/projects", url.Values{"name": {k.t.Namespace}}), auth)
	if err != nil {
		return repoPage{}, err
	}
	projectID := -1
	for _, p := range projects {
		if p.Name == k.t.Namespace {
			projectID = p.ID
		}
	}
	if projectID < 0 {
		return repoPage{}, invalidSettings(fmt.Sprintf("the Harbor project %q does not exist", k.t.Namespace))
	}
	q := url.Values{"project_id": {strconv.Itoa(projectID)}, "page": {strconv.Itoa(page)}, "page_size": {listPageSize}}
	res, err := apiPage[[]nameItem](ctx, k, get(k.resolve(harborV1+"/repositories", q), auth), page)
	if err != nil {
		return repoPage{}, err
	}
	names := make([]string, len(res.items))
	for i, it := range res.items {
		names[i] = it.Name
	}
	return repoPage{names: namesBelow(k.t.Namespace, names), next: res.next}, nil
}

// githubHeader is the header of a request of the GitHub API: the token is the bearer.
func githubHeader(k *call) http.Header {
	h := http.Header{}
	h.Set("Accept", "application/vnd.github.v3+json")
	if k.t.Credential.Secret != "" {
		h.Set("Authorization", "Bearer "+k.t.Credential.Secret)
	}
	return h
}

// githubCall is the call whose base is the GitHub API.
func (k *call) githubCall() (*call, error) {
	base, err := url.Parse(strings.TrimRight(k.c.o.GitHubAPI, "/"))
	if err != nil || base.Host == "" {
		return nil, invalidSettings("the address of the GitHub API is not valid")
	}
	g := *k
	g.base = base
	g.header = githubHeader(k)
	return &g, nil
}

func listGitHub(ctx context.Context, k *call, cursor string) (repoPage, error) {
	kind := settingOf(k.t.NamespaceSettings, "owner_kind")
	if kind != "users" && kind != "orgs" {
		return repoPage{}, invalidSettings("the namespace settings of a github registry need owner_kind users or orgs")
	}
	page, err := pageNumber(cursor)
	if err != nil {
		return repoPage{}, err
	}
	g, err := k.githubCall()
	if err != nil {
		return repoPage{}, err
	}
	q := url.Values{"package_type": {"container"}, "per_page": {listPageSize}, "page": {strconv.Itoa(page)}}
	target, err := g.resolveEscaped("/"+kind+"/"+url.PathEscape(k.t.Namespace)+"/packages", q)
	if err != nil {
		return repoPage{}, err
	}
	res, err := apiPage[[]nameItem](ctx, g, get(target, g.header), page)
	if isNotFound(err) {
		return repoPage{}, invalidSettings(fmt.Sprintf("the GitHub owner %q does not exist", k.t.Namespace))
	}
	if err != nil {
		return repoPage{}, err
	}
	names := make([]string, len(res.items))
	for i, it := range res.items {
		names[i] = it.Name
	}
	return repoPage{names: names, next: res.next}, nil
}

func reachGitHub(ctx context.Context, k *call) ([]string, error) {
	g, err := k.githubCall()
	if err != nil {
		return nil, err
	}
	type login struct {
		Login string `json:"login"`
	}
	me, err := getJSON[login](ctx, g, g.resolve("/user", nil), g.header)
	if err != nil {
		return nil, err
	}
	names := []string{me.Login}
	for page := 1; page <= maxListPages; page++ {
		q := url.Values{"per_page": {listPageSize}, "page": {strconv.Itoa(page)}}
		res, err := apiPage[[]login](ctx, g, get(g.resolve("/user/orgs", q), g.header), page)
		if err != nil {
			return nil, err
		}
		for _, o := range res.items {
			names = append(names, o.Login)
		}
		if res.next == "" {
			return names, nil
		}
	}
	return nil, reachTooLarge("the organizations")
}

// gitlabCall is the call whose base is the API endpoint of the server settings, with the
// header of its requests.
func gitlabCall(k *call) (*call, error) {
	endpoint := settingOf(k.t.ServerSettings, "api_endpoint")
	if endpoint == "" {
		return nil, invalidSettings("the server settings of a gitlab registry need api_endpoint")
	}
	base, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, invalidSettings("the api_endpoint of the server settings is not an http or https address")
	}
	g := *k
	g.base = base
	g.header = http.Header{}
	g.header.Set("Accept", "application/json")
	if k.t.Credential.Secret != "" {
		g.header.Set("PRIVATE-TOKEN", k.t.Credential.Secret)
	}
	return &g, nil
}

func listGitLab(ctx context.Context, k *call, cursor string) (repoPage, error) {
	page, err := pageNumber(cursor)
	if err != nil {
		return repoPage{}, err
	}
	g, err := gitlabCall(k)
	if err != nil {
		return repoPage{}, err
	}
	q := url.Values{"per_page": {listPageSize}, "page": {strconv.Itoa(page)}}
	target, err := g.resolveEscaped("/api/v4/projects/"+url.PathEscape(k.t.Namespace)+"/registry/repositories", q)
	if err != nil {
		return repoPage{}, err
	}
	res, err := apiPage[[]pathItem](ctx, g, get(target, g.header), page)
	if isNotFound(err) {
		return repoPage{}, invalidSettings(fmt.Sprintf("the GitLab project %q does not exist", k.t.Namespace))
	}
	if err != nil {
		return repoPage{}, err
	}
	names := make([]string, len(res.items))
	for i, it := range res.items {
		names[i] = it.Path
	}
	return repoPage{names: namesBelow(k.t.Namespace, names), next: res.next}, nil
}

func reachGitLab(ctx context.Context, k *call) ([]string, error) {
	g, err := gitlabCall(k)
	if err != nil {
		return nil, err
	}
	type project struct {
		Path string `json:"path_with_namespace"`
	}
	var names []string
	for page := 1; page <= maxListPages; page++ {
		q := url.Values{"membership": {"true"}, "simple": {"true"}, "per_page": {listPageSize}, "page": {strconv.Itoa(page)}}
		res, err := apiPage[[]project](ctx, g, get(g.resolve("/api/v4/projects", q), g.header), page)
		if err != nil {
			return nil, err
		}
		for _, it := range res.items {
			names = append(names, it.Path)
		}
		if res.next == "" {
			return names, nil
		}
	}
	return nil, reachTooLarge("the projects")
}
