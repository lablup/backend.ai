package middleware

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// ActAsHeader names the user a request of a superadmin runs as.
const ActAsHeader = "X-BackendAI-Act-As"

// ActAsUsers reads the user a request acts as.
type ActAsUsers interface {
	// UserByID reads a user. The bool is false when no such user exists.
	UserByID(ctx context.Context, id entity.UserID) (login.Facts, bool, error)
	// SystemRole maps the role of a user. It fails for a role it does not know.
	SystemRole(userRole string) (rbac.SystemRole, error)
}

// ActAs runs a request with the ActAsHeader as the user the header names: ActedAs of the actor
// becomes that user, and Requester and Method stay. Only a login session of a superadmin may send
// it, and the user has to be one who may log in. A request that is refused does not reach the
// handler, and a nil users refuses every request with the header. A request without the header
// or without an actor passes on as it is. It runs right after Authenticate.
func ActAs(users ActAsUsers) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			actor, ok := requestctx.ActorFrom(r.Context())
			values := r.Header.Values(ActAsHeader)
			if !ok || len(values) == 0 {
				next.ServeHTTP(w, r)
				return
			}
			target, err := actAsTarget(r.Context(), users, actor, values)
			if err != nil {
				problem.Write(w, r, err)
				return
			}
			actor.ActedAs = target
			next.ServeHTTP(w, r.WithContext(requestctx.WithActor(r.Context(), actor)))
		})
	}
}

// actAsError is an error of the act-as header.
func actAsError(kind errcode.Kind, msg string) *errcode.Error {
	return errcode.NewSystem("auth", "act_as", kind).WithMsg(msg)
}

// actAsTarget returns the user the header values name, if actor may act as that user. The
// requester is checked before a user is read, so others learn nothing of which users exist.
func actAsTarget(ctx context.Context, users ActAsUsers, actor requestctx.Actor, values []string) (requestctx.ActorUser, error) {
	var none requestctx.ActorUser
	switch {
	case users == nil:
		return none, actAsError(errcode.Forbidden, "acting as another user is not available")
	case actor.Method != requestctx.AuthMethodLoginSession:
		return none, actAsError(errcode.Forbidden, "only a login session may act as another user")
	case actor.Requester.Role != rbac.Superadmin:
		return none, actAsError(errcode.Forbidden, "only a superadmin may act as another user")
	}
	// uuid.Parse takes the urn and the braced forms too; the standard form is the 36 characters.
	const uuidLength = len("00000000-0000-0000-0000-000000000000")
	if len(values) != 1 || len(values[0]) != uuidLength {
		return none, actAsError(errcode.InvalidInput, ActAsHeader+" is one user UUID")
	}
	id, err := uuid.Parse(values[0])
	if err != nil {
		return none, actAsError(errcode.InvalidInput, ActAsHeader+" is one user UUID")
	}
	facts, found, err := users.UserByID(ctx, entity.NewID[entity.UserKind](id))
	switch {
	case err != nil:
		return none, actAsError(errcode.Internal, "").Wrap(err)
	case !found:
		return none, actAsError(errcode.NotFound, "the user to act as does not exist")
	case !facts.MayLogin() || facts.NoLoginAllowed():
		return none, actAsError(errcode.Forbidden, "the user to act as may not log in")
	}
	role, err := users.SystemRole(facts.Role)
	if err != nil {
		return none, actAsError(errcode.Internal, "").Wrap(err)
	}
	return requestctx.ActorUser{ID: facts.ID, Role: role, DomainID: facts.DomainID}, nil
}
