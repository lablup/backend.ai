// Package agentimagepurge is the routine that sends the image purge requests of the agents to
// their runtime. Every CheckInterval it reads the pending requests, asks the runtime to delete
// the images of each, and ends the request: succeeded when every image was deleted, failed
// otherwise, with the error of each image. A request fails alone: a call that failed or took longer than CallTimeout, a
// request older than Expiry (by the clock of the database), and every request while the worker
// has no runtime. A new request asks again. The store and the runtime
// are behind interfaces, so a test runs the routine with fakes.
package agentimagepurge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the routine name and the lease name.
const Name = "agent_image_purge"

// The messages of a request that was not sent to the runtime.
const (
	NoRuntimeMessage = "the worker has no agent runtime"
	ExpiredMessage   = "expired"
)

// Store reads the pending requests and ends them (`store/worker/agent`).
type Store interface {
	PendingImagePurges(ctx context.Context, limit int32, expiry time.Duration) ([]agent.PurgeRequest, error)
	FinishImagePurge(ctx context.Context, a agent.PurgeAnswer) error
}

// Runtime deletes images from the disk of an agent. It answers for each image of the call.
type Runtime interface {
	PurgeImages(ctx context.Context, c agent.PurgeImagesCall) ([]agent.PurgeImageReply, error)
}

// Options are the tunables of the routine.
type Options struct {
	// CheckInterval is the time between two reads of the requests.
	CheckInterval time.Duration
	// Batch is the number of requests one read returns.
	Batch int32
	// CallTimeout bounds one call to the runtime.
	CallTimeout time.Duration
	// Expiry is how long a request may stay pending before it fails as expired.
	Expiry time.Duration
}

// Validate checks the options.
func (o Options) Validate() error {
	if o.CheckInterval <= 0 || o.Batch <= 0 || o.CallTimeout <= 0 || o.Expiry <= 0 {
		return fmt.Errorf("agent image purge options: check interval, batch, call timeout and expiry must be positive: %+v", o)
	}
	return nil
}

// Routine runs the requests. Build it with New.
type Routine struct {
	store Store
	rt    Runtime
	clock reconcile.Clock
	opts  Options
}

// New returns the Routine. With a nil runtime every pending request fails with NoRuntimeMessage.
//
// A runtime that is a nil pointer inside the interface is not detected: pass a nil interface.
func New(store Store, rt Runtime, clock reconcile.Clock, opts Options) (*Routine, error) {
	if store == nil || clock == nil {
		return nil, errors.New("agent image purge: store and clock are required")
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	return &Routine{store: store, rt: rt, clock: clock, opts: opts}, nil
}

// Name returns the routine name.
func (*Routine) Name() string { return Name }

// Run sends the requests until ctx ends. A failed pass is logged and the next one runs after the
// interval.
func (r *Routine) Run(ctx context.Context) error {
	for {
		if err := r.Check(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "agent image purge failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-r.clock.After(r.opts.CheckInterval):
		}
	}
}

// Check ends the pending requests, a batch at a time, until a batch is not full, and returns the
// first error of the store.
func (r *Routine) Check(ctx context.Context) error {
	for {
		reqs, err := r.store.PendingImagePurges(ctx, r.opts.Batch, r.opts.Expiry)
		if err != nil {
			return err
		}
		for _, req := range reqs {
			if err := r.store.FinishImagePurge(ctx, r.answer(ctx, req)); err != nil {
				return err
			}
		}
		if int64(len(reqs)) < int64(r.opts.Batch) {
			return nil
		}
	}
}

// answer sends the request to the runtime and returns how it ended.
func (r *Routine) answer(ctx context.Context, req agent.PurgeRequest) agent.PurgeAnswer {
	failed := func(msg string) agent.PurgeAnswer {
		return agent.PurgeAnswer{ID: req.ID, Status: agent.PurgeFailed, Message: msg}
	}
	switch {
	case r.rt == nil:
		return failed(NoRuntimeMessage)
	case req.Expired:
		return failed(ExpiredMessage)
	}
	callCtx, cancel := context.WithTimeout(ctx, r.opts.CallTimeout)
	defer cancel()
	replies, err := r.rt.PurgeImages(callCtx, req.Call())
	if err != nil {
		return failed(err.Error())
	}
	status, images := req.Settle(replies)
	return agent.PurgeAnswer{ID: req.ID, Status: status, Images: images}
}
