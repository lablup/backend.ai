package appwrite

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// Addresses writes the addresses of apps in the clusters; `environment.AppAddressRouter`
// implements it. A nil environment is the default one.
type Addresses interface {
	ApplyEndpoint(ctx context.Context, env *entity.ExecutionEnvironmentID, e appaddress.Endpoint) (appaddress.Reply, error)
	ApplyRoute(ctx context.Context, env *entity.ExecutionEnvironmentID, r appaddress.Route) (appaddress.Reply, error)
	ObserveRoutes(ctx context.Context, env *entity.ExecutionEnvironmentID, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error)
	DeleteRoute(ctx context.Context, env *entity.ExecutionEnvironmentID, route appaddress.RouteKey) error
	// Synced reports whether the routes of the environment can be observed; true for one that
	// cannot be asked at all, whose requests give the error.
	Synced(env *entity.ExecutionEnvironmentID) bool
}

// The reasons of a write of an address. An error of a cluster may hold its address, so its text
// goes to the log alone.
const (
	reasonRefused = "the cluster refused the address: "
	// reasonRouteAbsent is the reason of a written route the cluster does not have.
	reasonRouteAbsent = "HTTPRoute is absent"
)

// codeInvalid is the code of an address that is not written, as the runtimes give it.
const codeInvalid = "invalid"

// defaultRereadAfter is the default of Options.RereadAfter. A cluster answers for a written route
// within seconds.
const defaultRereadAfter = 250 * time.Millisecond

// defaultRereadFor is the default of Options.RereadFor. It is half of the default time of one
// write of an address, which the writes and the reads take the rest of.
const defaultRereadFor = 5 * time.Second

// Options are what a Writer is built from.
type Options struct {
	Addresses Addresses
	// WebUIOrigins are the origins the addresses of authenticated use allow.
	WebUIOrigins []string
	// RereadAfter is the wait before a written address the cluster has not answered for is read
	// again. Each later wait is twice the one before. Zero means 250ms.
	RereadAfter time.Duration
	// RereadFor is the most the waits of one write add up to, within the time of the write
	// (appaddress.Plan.Timeout). Zero means 5s.
	RereadFor time.Duration
}

// Writer writes planned addresses; it implements appaddress.Writer. Build it with New.
type Writer struct {
	addresses Addresses
	// origins are the origins of the WebUI, which the addresses of authenticated use allow.
	origins []string
	reread  rereads
}

// New returns a Writer.
func New(opts Options) (Writer, error) {
	switch {
	case opts.Addresses == nil:
		return Writer{}, errors.New("app address writer: addresses is required")
	case opts.RereadAfter < 0:
		return Writer{}, errors.New("app address writer: the wait before an address is read again is negative")
	case opts.RereadFor < 0:
		return Writer{}, errors.New("app address writer: the time an address is read again for is negative")
	}
	return Writer{addresses: opts.Addresses, origins: opts.WebUIOrigins, reread: rereads{
		after: cmp.Or(opts.RereadAfter, defaultRereadAfter),
		total: cmp.Or(opts.RereadFor, defaultRereadFor),
	}}, nil
}

// rereads is how a written address the cluster has not answered for is read again: after a wait,
// then after twice that, and so on while the waits add up to total at most.
type rereads struct {
	after time.Duration
	total time.Duration
}

// batch is what the writes of one batch learned of the environments, the zero id for the default
// one: the ones whose request timed out, which are not asked again, and the ones that did not
// answer for a route in the whole time of the rereads, whose next routes are read once.
type batch struct {
	writer    Writer
	timedOut  map[entity.ExecutionEnvironmentID]bool
	unsettled map[entity.ExecutionEnvironmentID]bool
}

// NewBatch returns a batch that has learned nothing of the environments.
func (a Writer) NewBatch() appaddress.Batch {
	return batch{writer: a, timedOut: map[entity.ExecutionEnvironmentID]bool{}, unsettled: map[entity.ExecutionEnvironmentID]bool{}}
}

// Write writes what plan says and returns what the cluster says of it.
func (b batch) Write(ctx context.Context, plan appaddress.Plan) appaddress.Write {
	return b.writer.write(ctx, plan, b)
}

// write writes one address and returns what the cluster says of it.
//
// The previous address goes to its own route first: writing the new one closes it on the route of
// the frontend, so nothing is written there when that fails. While the new one cannot be written,
// the route of the frontend takes the previous one too, so that it has the ratio of now. The route
// of the previous address is deleted once the new one is applied, also one a move back left.
func (a Writer) write(ctx context.Context, plan appaddress.Plan, b batch) appaddress.Write {
	left := appaddress.Write{Plan: plan, State: plan.State, Reason: plan.Reason}
	if plan.State != "" && plan.Previous == nil {
		return left
	}
	unreached := appaddress.Write{Plan: plan, State: appaddress.FrontendPending, Reason: appaddress.ReasonUnreached, Unreached: true}
	var env entity.ExecutionEnvironmentID
	if plan.EnvironmentID != nil {
		env = *plan.EnvironmentID
	}
	if b.timedOut[env] {
		return unreached
	}
	call, cancel := context.WithTimeout(ctx, plan.Timeout)
	defer cancel()
	failed := func(err error) appaddress.Write {
		b.timedOut[env] = call.Err() != nil
		slog.WarnContext(ctx, "write the address of the app failed", "ingress_frontend", plan.Address.Frontend, "error", err)
		return unreached
	}
	var previous appaddress.Address
	if plan.Previous != nil {
		previous = a.withOrigins(*plan.Previous, plan.PreviousAuthenticated)
		reply, err := a.apply(call, plan.EnvironmentID, previous)
		switch {
		case err != nil:
			return failed(err)
		case reply.Rejected && plan.State == "":
			return appaddress.Write{Plan: plan, State: appaddress.FrontendFailed, Reason: reasonRefused + reply.Code}
		case reply.Rejected:
			return left
		}
		previous.Previous = false
		if plan.State != "" {
			if _, err := a.apply(call, plan.EnvironmentID, previous); err != nil {
				return failed(err)
			}
			return left
		}
	}
	address := a.withOrigins(plan.Address, plan.Authenticated)
	reply, err := a.apply(call, plan.EnvironmentID, address)
	if err != nil {
		return failed(err)
	}
	if reply.Rejected {
		if plan.Previous != nil {
			if _, err := a.apply(call, plan.EnvironmentID, previous); err != nil {
				return failed(err)
			}
		}
		return appaddress.Write{Plan: plan, State: appaddress.FrontendFailed, Reason: reasonRefused + reply.Code}
	}
	// The objects are written, so an environment that does not answer has failed above. What one
	// that is not synced says of them is not known, and what is recorded stays.
	if !a.addresses.Synced(plan.EnvironmentID) {
		return appaddress.Write{Plan: plan, State: plan.State, Reason: plan.Reason, Deferred: true}
	}
	status, err := a.observe(call, plan.EnvironmentID, address.Frontend)
	if err == nil && status.State == appaddress.StatePending && !b.unsettled[env] {
		status = a.settle(call, plan.EnvironmentID, address.Frontend, status)
		b.unsettled[env] = status.State == appaddress.StatePending
	}
	switch {
	case err != nil:
		return failed(err)
	case status.State == appaddress.StateApplied:
		if err := a.addresses.DeleteRoute(call, plan.EnvironmentID, appaddress.RouteKey{Frontend: address.Frontend, Previous: true}); err != nil {
			return failed(err)
		}
		return appaddress.Write{Plan: plan, State: appaddress.FrontendApplied}
	case status.State == appaddress.StateRefused:
		return appaddress.Write{Plan: plan, State: appaddress.FrontendFailed, Reason: reasonRefused + status.Reason}
	}
	return appaddress.Write{Plan: plan, State: appaddress.FrontendPending, Reason: status.Reason}
}

// settle reads a written address again while the cluster has not answered for it and returns the
// last status read. A read that fails, or the end of the time of the write, ends it.
func (a Writer) settle(ctx context.Context, env *entity.ExecutionEnvironmentID, frontend ingressfrontend.FrontendID, last appaddress.Status) appaddress.Status {
	for wait, waited := a.reread.after, time.Duration(0); waited+wait <= a.reread.total; wait *= 2 {
		select {
		case <-ctx.Done():
			return last
		case <-time.After(wait):
		}
		waited += wait
		status, err := a.observe(ctx, env, frontend)
		if err != nil {
			return last
		}
		if last = status; status.State != appaddress.StatePending {
			break
		}
	}
	return last
}

// observe reads how far the route of the frontend is applied. An absent one is pending.
func (a Writer) observe(ctx context.Context, env *entity.ExecutionEnvironmentID, frontend ingressfrontend.FrontendID) (appaddress.Status, error) {
	reports, err := a.addresses.ObserveRoutes(ctx, env, []appaddress.RouteKey{{Frontend: frontend}})
	switch {
	case err != nil:
		return appaddress.Status{}, err
	case len(reports) != 1:
		return appaddress.Status{}, fmt.Errorf("%d reports of one route", len(reports))
	case reports[0].State == appaddress.RouteAbsent:
		return appaddress.Status{State: appaddress.StatePending, Reason: reasonRouteAbsent}, nil
	}
	return appaddress.Status{State: appaddress.State(reports[0].State), Reason: reports[0].Reason}, nil
}

// withOrigins adds the origins of the WebUI to an address of authenticated use.
func (a Writer) withOrigins(address appaddress.Address, authenticated bool) appaddress.Address {
	if authenticated {
		address.AllowedOrigins = a.origins
	}
	return address
}

// apply writes the endpoints of the address and then its route, and logs a rejection.
func (a Writer) apply(ctx context.Context, env *entity.ExecutionEnvironmentID, address appaddress.Address) (appaddress.Reply, error) {
	reply, err := a.applyObjects(ctx, env, address)
	if err == nil && reply.Rejected {
		slog.WarnContext(ctx, "the cluster refused the address of the app", "ingress_frontend", address.Frontend,
			"previous", address.Previous, "code", reply.Code, "message", reply.Message)
	}
	return reply, err
}

// applyObjects checks the whole address first, so that a refused one leaves no endpoint.
func (a Writer) applyObjects(ctx context.Context, env *entity.ExecutionEnvironmentID, address appaddress.Address) (appaddress.Reply, error) {
	if message := invalid(address); message != "" {
		return appaddress.Reply{Rejected: true, Code: codeInvalid, Message: message}, nil
	}
	for _, e := range address.Endpoints() {
		if reply, err := a.addresses.ApplyEndpoint(ctx, env, e); err != nil || reply.Rejected {
			return reply, err
		}
	}
	return a.addresses.ApplyRoute(ctx, env, address.Route())
}

// invalid says why the address cannot be written, empty when it can.
func invalid(address appaddress.Address) string {
	if len(address.Groups) > 0 && address.Session != nil {
		return "the address has both replica groups and a session"
	}
	if message := address.Route().Invalid(); message != "" {
		return message
	}
	for _, e := range address.Endpoints() {
		if message := e.Invalid(); message != "" {
			return message
		}
	}
	if !slices.ContainsFunc(address.Backends, func(b appaddress.Backend) bool { return b.ID == address.Backend }) {
		return "the backend of the frontend is not one of the address"
	}
	return ""
}
