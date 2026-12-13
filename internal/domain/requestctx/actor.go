package requestctx

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

type actorKey struct{}

// ActorKind is who makes the changes: a user or the worker.
type ActorKind string

// The kinds of an actor.
const (
	ActorUser   ActorKind = "user"
	ActorWorker ActorKind = "worker"
)

// Actor is who makes the changes of a request or of a worker run. Requester is the user who
// sent the request and ActedAs the user the request runs as; they are the same user unless
// the request acts as another. Both are zero for the worker.
type Actor struct {
	Kind      ActorKind
	Requester entity.UserID
	ActedAs   entity.UserID
}

// UserActor is the actor of a request of requester that runs as actedAs.
func UserActor(requester, actedAs entity.UserID) Actor {
	return Actor{Kind: ActorUser, Requester: requester, ActedAs: actedAs}
}

// WorkerActor is the actor of the worker.
func WorkerActor() Actor { return Actor{Kind: ActorWorker} }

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
