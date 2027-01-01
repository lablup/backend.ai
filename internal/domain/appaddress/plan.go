package appaddress

import (
	"net"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// FrontendState is the state an ingress frontend is left in.
type FrontendState string

// The states. An empty one in a Plan is an address to write.
const (
	FrontendPending FrontendState = "pending"
	FrontendApplied FrontendState = "applied"
	FrontendFailed  FrontendState = "failed"
)

// The reasons of a Plan whose address is not written.
const (
	ReasonNoIngressGateway = "the cluster has no ingress gateway of the ingress gateway group"
	ReasonNoDomain         = "the ingress gateway group has no domain"
	ReasonNoExtAuthz       = "the ext_authz settings of the ingress gateway are not applied"
	ReasonNoGroups         = "the deployment has no replica group to send requests to"
	ReasonNoApp            = "the session has no app of the name of the backend"

	ReasonNoPreviousExtAuthz = "the ext_authz settings of the ingress gateway of the previous address are not applied"
)

// Target is what was read of one ingress frontend for its write.
type Target struct {
	Frontend      ingressfrontend.FrontendID
	EnvironmentID *entity.ExecutionEnvironmentID
	Subdomain     string
	// Domain is the wildcard domain of the ingress gateway group, empty when it has none.
	Domain string
	Port   int32
	// Authenticated is a frontend of a group of authenticated use.
	Authenticated bool
	// HasIngressGateway is whether the cluster of the deployment has an ingress gateway of the group, whose
	// Gateway Namespace and Name are.
	HasIngressGateway             bool
	GatewayNamespace, GatewayName string
	// ExtAuthzApplied is whether that Gateway has its ext_authz settings applied.
	ExtAuthzApplied bool
	Backend         ingressfrontend.BackendID
	// Backends are all backends of the deployment or the session.
	Backends []Backend
	// Groups are the replica groups that take a share of the requests.
	Groups []TargetGroup
	// Session is the session of the frontend and its main kernel, nil for a deployment, which has
	// Groups.
	Session *Session
	// Previous is the address the frontend had before the current one and keeps open until the
	// current one is applied, nil when there is none. One that was never applied is not open, so
	// it is nil too.
	Previous *PreviousTarget
	// Timeout is the most the requests of the write may take.
	Timeout time.Duration
}

// PreviousTarget is what was read of the previous address of a frontend, as the fields of the same
// names of Target.
type PreviousTarget struct {
	Subdomain, Domain             string
	Port                          int32
	Authenticated                 bool
	HasIngressGateway             bool
	GatewayNamespace, GatewayName string
	ExtAuthzApplied               bool
}

// TargetGroup is a replica group as it was read.
type TargetGroup struct {
	ID     uuid.UUID
	Weight int32
	// Receiving is whether it has a replica to receive requests.
	Receiving bool
}

// Hostname is the host name of the address of the name in an ingress gateway group of the
// wildcard domain.
func Hostname(subdomain, domain string) string { return subdomain + "." + domain }

// Plan decides what the frontend is written as, or the state it is left in without a write: it
// fails with no ingress gateway or no domain, and waits for the ext_authz settings of a frontend of
// authenticated use or for a replica group. The previous address is planned beside it, whatever
// becomes of the current one. A previous address of authenticated use without the ext_authz
// settings holds the current one back: the frontend waits and nothing is written, as writing the
// new one would close the previous one.
func (t Target) Plan() Plan {
	host := Hostname(t.Subdomain, t.Domain)
	p := Plan{
		EnvironmentID: t.EnvironmentID, Authenticated: t.Authenticated, URL: "https://" + host, Timeout: t.Timeout,
		Address: Address{
			Frontend: t.Frontend, Hostname: host, Backend: t.Backend, Backends: t.Backends, Groups: t.shares(),
			Session: t.Session,
			Gateway: Gateway{Namespace: t.GatewayNamespace, Name: t.GatewayName, Port: t.Port},
		},
	}
	if t.Port != ingressfrontend.DefaultHTTPSPort {
		p.URL = "https://" + net.JoinHostPort(host, strconv.Itoa(int(t.Port)))
	}
	switch {
	case !t.HasIngressGateway:
		p.State, p.Reason = FrontendFailed, ReasonNoIngressGateway
	case t.Domain == "":
		p.State, p.Reason = FrontendFailed, ReasonNoDomain
	case t.Session != nil && !slices.ContainsFunc(t.Backends, func(b Backend) bool { return b.ID == t.Backend }):
		p.State, p.Reason = FrontendFailed, ReasonNoApp
	case t.Authenticated && !t.ExtAuthzApplied:
		p.State, p.Reason = FrontendPending, ReasonNoExtAuthz
	case t.nowhereToSend():
		p.State, p.Reason = FrontendPending, ReasonNoGroups
	}
	p.Previous, p.PreviousAuthenticated = t.previous()
	if t.previousWaits() {
		p.State, p.Reason = FrontendPending, ReasonNoPreviousExtAuthz
	}
	return p
}

// previousWaits reports whether the previous address can be kept open but for its ext_authz
// settings, which are applied again later.
func (t Target) previousWaits() bool {
	old := t.Previous
	return old != nil && old.HasIngressGateway && old.Domain != "" && old.Authenticated && !old.ExtAuthzApplied
}

// previous is the previous address as it is written and whether it is of authenticated use. It is
// nil with none, and when it cannot be written: with no ingress gateway, domain or replica group,
// and for authenticated use without the ext_authz settings, as it would take requests unchecked.
func (t Target) previous() (*Address, bool) {
	old := t.Previous
	if old == nil || !old.HasIngressGateway || old.Domain == "" || t.nowhereToSend() ||
		(old.Authenticated && !old.ExtAuthzApplied) {
		return nil, false
	}
	return &Address{
		Frontend: t.Frontend, Previous: true, Hostname: Hostname(old.Subdomain, old.Domain),
		Backend: t.Backend, Backends: t.Backends, Groups: t.shares(), Session: t.Session,
		Gateway: Gateway{Namespace: old.GatewayNamespace, Name: old.GatewayName, Port: old.Port},
	}, old.Authenticated
}

// nowhereToSend reports a deployment with no replica group. A session sends to its main kernel.
func (t Target) nowhereToSend() bool { return len(t.Groups) == 0 && t.Session == nil }

// shares gives each group its ratio. A group with no replica to receive requests gets 0 when
// another has one; when none has, the ratios stay.
func (t Target) shares() []Group {
	receiving := slices.ContainsFunc(t.Groups, func(g TargetGroup) bool { return g.Receiving })
	out := make([]Group, 0, len(t.Groups))
	for _, g := range t.Groups {
		share := Group{ID: g.ID, Weight: g.Weight}
		if receiving && !g.Receiving {
			share.Weight = 0
		}
		out = append(out, share)
	}
	return out
}

// Plan is what one pending ingress frontend is to be written as.
type Plan struct {
	EnvironmentID *entity.ExecutionEnvironmentID
	// Authenticated is a frontend of a group of authenticated use, whose Gateway has its
	// ext_authz settings applied when State is empty.
	Authenticated bool
	// Address has no AllowedOrigins.
	Address Address
	// Previous is the previous address to keep open, nil for none, with no AllowedOrigins;
	// PreviousAuthenticated is whether it is of authenticated use.
	Previous              *Address
	PreviousAuthenticated bool
	URL                   string
	// State, when set, is recorded with Reason and nothing is written.
	State  FrontendState
	Reason string
	// Timeout is the most the requests of the write may take.
	Timeout time.Duration
}

// Write is what writing a Plan gave.
type Write struct {
	Plan   Plan
	State  FrontendState
	Reason string
	// Unreached is a cluster that could not be asked: the write is tried again after the
	// backoff.
	Unreached bool
	// Deferred is a write whose result cannot be read yet, as the environment is not synced:
	// nothing is recorded of it, and the frontend is written again.
	Deferred bool
}

// Record is what is recorded of a Write on its frontend.
type Record struct {
	State  FrontendState
	Reason string
	// URL is set for an applied address alone.
	URL string
}

// Record returns what is recorded when now is the plan of the frontend. A plan that is no longer
// the one written leaves it pending, so that it is written again.
func (w Write) Record(now Plan) Record {
	switch {
	case !reflect.DeepEqual(now, w.Plan):
		return Record{State: FrontendPending}
	case w.State == FrontendApplied:
		return Record{State: w.State, Reason: w.Reason, URL: w.Plan.URL}
	}
	return Record{State: w.State, Reason: w.Reason}
}

// ReasonUnreached is the reason of a frontend whose cluster could not be asked. The backoff of
// its deployment decides when it is written again, not the recheck time.
const ReasonUnreached = "the request to the cluster failed"

// ReasonNoRouteStatus is the reason of a frontend whose route Envoy Gateway has written no status
// of for its Gateway: the cluster has no controller of it, or it has not answered yet.
const ReasonNoRouteStatus = "no status of Envoy Gateway for the Gateway yet"
