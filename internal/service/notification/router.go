package notificationservice

import (
	"context"
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
)

// Sender sends a message to a channel. It is the call to the outside.
type Sender interface {
	// Types are the channel types the sender sends to.
	Types() []string
	// Send sends the message. An error is a failed attempt.
	Send(ctx context.Context, m notificationdispatch.Message) error
}

// Router sends a message with the sender of its channel type. Build it with NewRouter.
type Router struct {
	senders []Sender
}

// NewRouter returns a Router over senders. The first sender of a type sends to it.
func NewRouter(senders ...Sender) *Router {
	return &Router{senders: senders}
}

// Types are the channel types of the senders.
func (r *Router) Types() []string {
	var out []string
	for _, s := range r.senders {
		for _, t := range s.Types() {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// Send sends the message with the sender of its channel type. A type with no sender is an error.
func (r *Router) Send(ctx context.Context, m notificationdispatch.Message) error {
	for _, s := range r.senders {
		if slices.Contains(s.Types(), m.Channel.Type) {
			return s.Send(ctx, m)
		}
	}
	return fmt.Errorf("no sender for the channel type %q", m.Channel.Type)
}
