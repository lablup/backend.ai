package app

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/middleware"
	domainsrest "github.com/lablup/backend.ai/internal/api/rest/domains"
	kernelgroupsrest "github.com/lablup/backend.ai/internal/api/rest/kernelgroups"
	kernelsrest "github.com/lablup/backend.ai/internal/api/rest/kernels"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	resourceallocationsrest "github.com/lablup/backend.ai/internal/api/rest/resourceallocations"
	sessionsrest "github.com/lablup/backend.ai/internal/api/rest/sessions"
	historyrest "github.com/lablup/backend.ai/internal/api/rest/transitionhistory"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

const (
	// apiPrefix is the path every REST tag and the GraphQL endpoint live under.
	apiPrefix = "/api"
	// graphQLPath is the path of the GraphQL endpoint.
	graphQLPath = apiPrefix + "/admin/gql"
)

// restMount registers the routes of one REST tag on mux below baseURL.
type restMount = func(mux *http.ServeMux, baseURL string, v *validate.Validator)

// restMounts lists the REST tags that moved, each mounted on the store of its entity: the
// domain and the history here, every other entity through its slot.
func restMounts(st stores) []restMount {
	mounts := []restMount{
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) {
			domainsrest.Mount(mux, baseURL, domainapi.Stores{Domains: st.domain, Registries: st.domain.Registries()}, v)
		},
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) {
			historyrest.Mount(mux, baseURL, st.history, v)
		},
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) {
			sessionsrest.Mount(mux, baseURL, st.session, v)
		},
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) {
			kernelsrest.Mount(mux, baseURL, v)
		},
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) {
			kernelgroupsrest.Mount(mux, baseURL, v)
		},
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) {
			resourceallocationsrest.Mount(mux, baseURL, v)
		},
	}
	for _, sl := range st.slots {
		mounts = append(mounts, sl.mount)
	}
	return mounts
}

// executableSchema returns the GraphQL schema with its root resolver.
func executableSchema(st stores, opts resolver.Options) (graphql.ExecutableSchema, error) {
	root, err := rootResolver(st, opts)
	if err != nil {
		return nil, err
	}
	return gen.NewExecutableSchema(gen.Config{Resolvers: root}), nil
}

// rootResolver returns the root resolver of the GraphQL schema.
func rootResolver(st stores, opts resolver.Options) (*resolver.Resolver, error) {
	if err := st.check(); err != nil {
		return nil, err
	}
	root, err := resolver.New(domainapi.Stores{Domains: st.domain, Registries: st.domain.Registries()}, st.history)
	if err != nil {
		return nil, err
	}
	root.Options = opts
	for _, sl := range st.slots {
		if err := sl.connect(root); err != nil {
			return nil, err
		}
	}
	return root, nil
}

// newHandler builds the handler of the server from the stores that are ready: the /api
// routes behind the middleware, mounted on the root mux.
func newHandler(st stores, auth middleware.Authenticator, positions middleware.PositionReader, opts resolver.Options) (http.Handler, error) {
	if err := st.check(); err != nil {
		return nil, fmt.Errorf("build the routes: %w", err)
	}
	root, err := rootResolver(st, opts)
	if err != nil {
		return nil, fmt.Errorf("build the GraphQL schema: %w", err)
	}
	if auth == nil {
		auth = noAuthenticator{}
	}
	parts := apiParts{
		mounts:    restMounts(st),
		schema:    gen.NewExecutableSchema(gen.Config{Resolvers: root}),
		resolver:  root,
		auth:      auth,
		validator: validate.New(),
		positions: positions,
		open:      openPaths(st.slots),
		authenticate: func(open []string) middleware.Middleware {
			return middleware.Open(open...).Except(middleware.Authenticate(auth))
		},
	}
	if err := parts.check(); err != nil {
		return nil, fmt.Errorf("build the routes: %w", err)
	}
	api := apiHandler(parts)
	mux := http.NewServeMux()
	mux.Handle(apiPrefix, api)
	mux.Handle(apiPrefix+"/", api)
	return mux, nil
}

// check fails when open paths have no authenticate to honor them: they would be dropped and
// the paths would stay authenticated. It fails too for an open path that is the GraphQL
// endpoint, is not "<METHOD> /api/...", or is not the exact pattern a mount registers: an
// open path that no route answers would leave a typo unnoticed.
func (p apiParts) check() error {
	if len(p.open) == 0 {
		return nil
	}
	if p.authenticate == nil {
		return fmt.Errorf("the slots list open paths %v but no authenticate honors them", p.open)
	}
	mux := http.NewServeMux()
	for _, mount := range p.mounts {
		mount(mux, apiPrefix, p.validator)
	}
	for _, open := range p.open {
		method, path, ok := strings.Cut(open, " ")
		if !ok || method == "" || !strings.HasPrefix(path, apiPrefix+"/") {
			return fmt.Errorf("open path %q is not \"<METHOD> /api/...\"", open)
		}
		if strings.Contains(path, "{") {
			return fmt.Errorf("open paths cannot have path variables: %q", open)
		}
		if path == graphQLPath {
			return fmt.Errorf("open path %q is the GraphQL endpoint", open)
		}
		req, err := http.NewRequest(method, path, nil)
		if err != nil {
			return fmt.Errorf("open path %q: %w", open, err)
		}
		if _, pattern := mux.Handler(req); pattern != open {
			return fmt.Errorf("open path %q is not a route a mount registers (matched %q)", open, pattern)
		}
	}
	return nil
}

// authentication returns the authentication middleware of the handler.
func (p apiParts) authentication() middleware.Middleware {
	if p.authenticate == nil {
		return middleware.Authenticate(p.auth)
	}
	return p.authenticate(p.open)
}

// noAuthenticator rejects every request: the manager has no Authenticator configured.
type noAuthenticator struct{}

func (noAuthenticator) Authenticate(*http.Request) (requestctx.ActorUser, error) {
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("no authenticator is configured")
}

// apiParts is what apiHandler builds the handler of /api from.
type apiParts struct {
	mounts    []restMount
	schema    graphql.ExecutableSchema
	auth      middleware.Authenticator
	validator *validate.Validator
	// resolver is the root resolver of schema, whose node loaders every GraphQL request gets;
	// nil gives the request none.
	resolver *resolver.Resolver
	// positions reads the write positions of the acting user; nil puts none in the context,
	// so every read runs on the primary.
	positions middleware.PositionReader
	// open lists the requests that skip authentication, each "<METHOD> /api/...".
	open []string
	// authenticate returns the authentication middleware given open. Nil means
	// middleware.Authenticate(auth) for every path.
	authenticate func(open []string) middleware.Middleware
}

// apiHandler returns the handler of every path under apiPrefix: the REST tags in
// p.mounts and the GraphQL endpoint of p.schema, behind the request id, client address,
// log, panic recovery, authentication and write positions middleware. A nil p.auth rejects
// every request with 401, except the open paths. A path no tag registered answers 404 to an
// authenticated caller.
func apiHandler(p apiParts) http.Handler {
	if p.auth == nil {
		p.auth = noAuthenticator{}
	}
	mux := http.NewServeMux()
	for _, mount := range p.mounts {
		mount(mux, apiPrefix, p.validator)
	}
	mux.Handle("POST "+graphQLPath, resolver.NewHandler(p.schema, p.validator, p.resolver))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		problem.Write(w, r, errcode.NewSystem("route", "dispatch", errcode.NotFound).WithMsg("no such route"))
	})
	chain := []middleware.Middleware{middleware.RequestID, middleware.ClientIP(nil), middleware.Log, middleware.Recover, p.authentication()}
	if p.positions != nil {
		chain = append(chain, middleware.WritePositions(p.positions))
	}
	return middleware.Chain(chain...)(mux)
}
