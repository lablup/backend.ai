package gatewayauthjob

import (
	"context"
	"log/slog"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
)

// removeUnused deletes the settings of the Gateways no authenticated ingress gateway uses.
func (j *Job) removeUnused(ctx context.Context) error {
	records, err := j.deps.Store.Unused(ctx, j.opts.Grace)
	if err != nil {
		return err
	}
	for _, r := range records {
		if err := j.remove(ctx, r); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "delete the settings of the Gateway failed", "gateway", r.Location.Name, "error", err)
		}
	}
	return nil
}

// remove deletes the settings of one unused Gateway and its record, or saves why they are kept.
func (j *Job) remove(ctx context.Context, r gatewayauth.Record) error {
	runtime, reason := j.runtimeOf(r.Location)
	switch {
	case reason == reasonStalled:
		return nil
	case reason != "":
		return j.keepUnused(ctx, r, reason)
	}
	deletion, err := j.deps.Store.PublicFrontends(ctx, r.Location)
	if err != nil {
		return err
	}
	// The Gateway may be used again and the lease lost since the records were read. The lease is
	// checked last.
	deletable, err := j.deps.Store.Deletable(ctx, r.Location)
	if err != nil || !deletable {
		return err
	}
	held, err := j.deps.Leases.Held(ctx, Name, j.deps.Holder)
	if err != nil || !held {
		return err
	}
	removal, err := runtime.DeleteGatewayAuth(ctx, deletion)
	if err != nil {
		slog.WarnContext(ctx, "delete the settings of the Gateway failed", "gateway", r.Location.Name, "error", err)
		return j.keepUnused(ctx, r, "delete the settings: the request to the cluster failed")
	}
	if len(removal.Foreign) > 0 {
		slog.WarnContext(ctx, "policies of the Gateway that Backend.AI did not make are left",
			"gateway", r.Location.Name, "kinds", removal.Foreign)
	}
	if !removal.Deleted() {
		names := make([]string, len(removal.Kept))
		for i, route := range removal.Kept {
			names[i] = route.Name
		}
		return j.keepUnused(ctx, r, "routes of the Gateway remain: "+strings.Join(names, ", "))
	}
	return j.deps.Store.Forget(ctx, r.Location)
}

// keepUnused saves why the settings of an unused Gateway are kept and logs a new reason.
func (j *Job) keepUnused(ctx context.Context, r gatewayauth.Record, reason string) error {
	if reason != r.Reason {
		slog.InfoContext(ctx, "the settings of an unused Gateway are kept", "gateway", r.Location.Name, "reason", reason)
	}
	return j.deps.Store.SetUnusedReason(ctx, r.Location, reason)
}
