package middleware

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// removeHeader lists the headers Envoy removes from an allowed request before the app gets it.
const removeHeader = "x-envoy-auth-headers-to-remove"

// The reasons a refusal is logged with. None tells whether the host has a frontend.
const (
	reasonNoComponentToken = "no_component_token"
	reasonDenied           = "denied"
)

// AppAccessStore is what ExtAuthz reads.
type AppAccessStore interface {
	// LookupAppFrontend reads the frontend of the address in the authenticated group of the
	// ingress of the component token.
	LookupAppFrontend(ctx context.Context, component ingressfrontend.TokenHash, address ingressfrontend.AppAddress) (ingressfrontend.AppFrontend, bool, error)
	// LookupAppCredential reads the token row of the presented token.
	LookupAppCredential(ctx context.Context, frontend ingressfrontendid.FrontendID, presented ingressfrontend.PresentedToken) (ingressfrontend.AccessCredential, bool, error)
	// CheckUse decides the USE of the acting user on target; a refusal is errcode Forbidden.
	CheckUse(ctx context.Context, target entity.RuntimeID) error
}

// RoleMapper maps the value of users.role. It fails for a role it does not know.
type RoleMapper interface {
	SystemRole(userRole string) (rbac.SystemRole, error)
}

// ExtAuthz answers the Envoy ext_authz (HTTP) request of an app request (BEP-1092). The request
// has the method, the host and the headers of the request of the app, and its path follows
// gatewayauth.AuthPath. The path, the query and the body are not read. 200 allows the request and
// names the headers to remove, 401 refuses it, and a 5xx, which Envoy refuses too, is a failure.
// It is outside the authentication of the users: Envoy proves itself with the component token.
type ExtAuthz struct {
	store AppAccessStore
	roles RoleMapper
	now   func() time.Time
}

// NewExtAuthz returns the handler. now is the clock of the expiry.
func NewExtAuthz(store AppAccessStore, roles RoleMapper, now func() time.Time) *ExtAuthz {
	return &ExtAuthz{store: store, roles: roles, now: now}
}

// verdict is how a request is answered: the reason of a refusal, or the headers to remove.
type verdict struct {
	refused string
	remove  []string
}

func denied() verdict { return verdict{refused: reasonDenied} }

// ServeHTTP implements http.Handler. It logs no path or query, a panic included: they are those of
// the app and may hold its secrets.
func (h *ExtAuthz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	recoverWith(refuse, http.HandlerFunc(h.serve)).ServeHTTP(w, r)
}

func (h *ExtAuthz) serve(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	got, err := h.judge(r)
	switch {
	case err != nil:
		refuse(w, r, errcode.NewSystem("auth", "authorize_app", errcode.Internal).Wrap(err))
	case got.refused != "":
		refuse(w, r, errcode.NewSystem("auth", "authorize_app", errcode.Unauthorized).WithMsg("the request is not allowed"))
	default:
		w.Header().Set(removeHeader, strings.Join(got.remove, ","))
		w.WriteHeader(http.StatusOK)
	}
	requestID, _ := requestctx.RequestIDFrom(r.Context())
	slog.InfoContext(r.Context(), "ext_authz", "method", r.Method, "allowed", err == nil && got.refused == "",
		"reason", got.refused, "duration", time.Since(start), "request_id", requestID)
}

// refuse is problem.Write without the path in the log.
func refuse(w http.ResponseWriter, r *http.Request, err error) {
	status, body := problem.Of(err)
	problem.Log(r.Context(), problem.Failure{Status: status, Code: body.ErrorCode, Err: err, Attrs: []slog.Attr{slog.String("method", r.Method)}})
	w.Header().Set("Content-Type", problem.ContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// judge applies the rows of the request decision table of BEP-1092 in order.
func (h *ExtAuthz) judge(r *http.Request) (verdict, error) {
	ctx := r.Context()
	component := r.Header.Values(gatewayauth.TokenHeader)
	if len(component) != 1 || component[0] == "" {
		return verdict{refused: reasonNoComponentToken}, nil
	}
	address, ok := ingressfrontend.ParseAppHost(r.Host)
	if !ok {
		return denied(), nil
	}
	frontend, found, err := h.store.LookupAppFrontend(ctx, ingressfrontend.HashComponentToken(component[0]), address)
	if err != nil || !found {
		return denied(), err
	}
	// A preflight carries no credential; the app or the Gateway answers it.
	if r.Method == http.MethodOptions && r.Header.Get("Origin") != "" && r.Header.Get("Access-Control-Request-Method") != "" {
		return verdict{remove: []string{gatewayauth.TokenHeader}}, nil
	}
	return h.judgeAccessToken(r, frontend)
}

func (h *ExtAuthz) judgeAccessToken(r *http.Request, frontend ingressfrontend.AppFrontend) (verdict, error) {
	ctx := r.Context()
	presented, ok := ingressfrontend.ParseAuthorization(r.Header.Values("Authorization"))
	if !ok {
		return denied(), nil
	}
	cred, found, err := h.store.LookupAppCredential(ctx, frontend.ID, presented)
	if err != nil || !found || !cred.Allows(frontend.ID, presented, h.now()) {
		return denied(), err
	}
	allowed := verdict{remove: []string{gatewayauth.TokenHeader, "authorization"}}
	if cred.User == nil {
		return allowed, nil
	}
	role, err := h.roles.SystemRole(cred.User.Role)
	if err != nil {
		return denied(), err
	}
	user := requestctx.ActorUser{ID: cred.User.ID, Role: role, DomainID: cred.User.DomainID}
	err = h.store.CheckUse(requestctx.WithActor(ctx, requestctx.UserActor(user, user)), frontend.Target)
	if kind, ok := errcode.KindOf(err); ok && kind == errcode.Forbidden {
		return denied(), nil
	}
	if err != nil {
		return denied(), err
	}
	return allowed, nil
}
