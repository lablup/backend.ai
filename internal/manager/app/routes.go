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
	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	domainsrest "github.com/lablup/backend.ai/internal/api/rest/domains"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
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
			domainsrest.Mount(mux, baseURL, domainapi.Stores{Domains: st.domain, Registries: st.domain.Registries(), Storage: st.storage}, v)
		},
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) {
			historyrest.Mount(mux, baseURL, st.history, v)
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

// serving is what the server adds to the handler: the write positions the middleware reads (nil
// without a standby), the cross-origin protection of the write requests (nil trusts no origin) and
// the users a request may act as (nil refuses the act-as header).
type serving struct {
	positions middleware.PositionReader
	origin    *http.CrossOriginProtection
	users     middleware.ActAsUsers
}

// newHandler builds the handler of the server from the stores that are ready: the /api
// routes behind the middleware, mounted on the root mux, and the ext_authz path before it.
func newHandler(st stores, auth middleware.Authenticator, sv serving, opts resolver.Options) (http.Handler, error) {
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
		positions: sv.positions,
		origin:    sv.origin,
		users:     sv.users,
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
	return withExtAuthz(st.slots, mux), nil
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

// skipsOriginCheck is true for the callbacks and the back-channel logout of a login method
// (`/v2/auth/redirect/<slug>/callback` and `/backchannel-logout`): the IdP calls them with a form,
// and the state and the login-start cookie verify them. The start of a redirect login is checked.
func skipsOriginCheck(r *http.Request) bool {
	p := r.URL.Path
	return strings.HasPrefix(p, apiPrefix+"/v2/auth/redirect/") && (strings.HasSuffix(p, "/callback") || strings.HasSuffix(p, "/backchannel-logout"))
}

// skipsJSONCheck is true for every request outside the JSON routes of the login (`/v2/auth`, the
// callbacks and the back-channel logout excepted): only they check the Content-Type of the body.
func skipsJSONCheck(r *http.Request) bool {
	return !strings.HasPrefix(r.URL.Path, apiPrefix+"/v2/auth/") || skipsOriginCheck(r)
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
	// origin is the cross-origin protection of the write requests; nil trusts no origin.
	origin *http.CrossOriginProtection
	// users reads the user of the act-as header; nil refuses a request with the header.
	users middleware.ActAsUsers
	// open lists the requests that skip authentication, each "<METHOD> /api/...".
	open []string
	// authenticate returns the authentication middleware given open. Nil means
	// middleware.Authenticate(auth) for every path.
	authenticate func(open []string) middleware.Middleware
}

// apiHandler returns the handler of every path under apiPrefix: the REST tags in
// p.mounts and the GraphQL endpoint of p.schema, behind the request id, client address,
// log, panic recovery, authentication, act-as and write positions middleware. A nil p.auth rejects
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
	chain := []middleware.Middleware{middleware.RequestID, middleware.ClientIP(nil), middleware.Log, middleware.Recover, middleware.RejectCookieWithBearer(authrest.SessionCookieName), middleware.OriginCheck(skipsOriginCheck, p.origin), middleware.RequireJSON(skipsJSONCheck), p.authentication(), middleware.ActAs(p.users)}
	if p.positions != nil {
		chain = append(chain, middleware.WritePositions(p.positions))
	}
	return middleware.Chain(chain...)(mux)
}
