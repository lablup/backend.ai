package requestctx

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

type actorKey struct{}

// ActorKind is who makes the changes: a user or the worker.
type ActorKind string

// The kinds of an actor.
const (
	ActorKindUser   ActorKind = "user"
	ActorKindWorker ActorKind = "worker"
)

// ActorUser is a user of an actor: the id, the system role and the domain of the user.
type ActorUser struct {
	ID       entity.UserID
	Role     rbac.SystemRole
	DomainID entity.DomainID
}

// Actor is who makes the changes of a request or of a worker run. Requester is the user who
// sent the request and ActedAs the user the request runs as; they are the same user unless
// the request acts as another. The gate decides for ActedAs, and the records name both.
// Both are zero for the worker. Method is how the requester was authenticated.
type Actor struct {
	Kind      ActorKind
	Requester ActorUser
	ActedAs   ActorUser
	Method    AuthMethod
}

// UserActor is the actor of a request of requester that runs as actedAs.
func UserActor(requester, actedAs ActorUser) Actor {
	return Actor{Kind: ActorKindUser, Requester: requester, ActedAs: actedAs}
}

// WorkerActor is the actor of the worker.
func WorkerActor() Actor { return Actor{Kind: ActorKindWorker} }

// WithActor returns a context carrying the actor.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom returns the actor in ctx. The bool is false when there is none or it has no
// kind.
func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok && a.Kind != ""
}

// ActsAsAnother reports whether the request of a user runs as another user than its requester.
func ActsAsAnother(ctx context.Context) bool {
	a, ok := ActorFrom(ctx)
	return ok && a.Kind == ActorKindUser && a.Requester.ID != a.ActedAs.ID
}

// ActingUser returns the user a request runs as. The bool is false when ctx has no actor,
// the actor is the worker, or the user has no role.
func ActingUser(ctx context.Context) (ActorUser, bool) {
	a, ok := ActorFrom(ctx)
	if !ok || a.Kind != ActorKindUser || a.ActedAs.Role == rbac.RoleUnknown {
		return ActorUser{}, false
	}
	return a.ActedAs, true
}
