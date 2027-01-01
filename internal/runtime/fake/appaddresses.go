package fake

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// codeInvalid is the code of the Kubernetes runtime for a request it does not take.
const codeInvalid = "invalid"

// appRoute is what the runtime holds of one route.
type appRoute struct {
	address appaddress.Address
	status  appaddress.Status
}

// AppAddresses is the fake runtime of app addresses. Build it with NewAppAddresses.
type AppAddresses struct {
	kernels *Kernels

	mu sync.Mutex
	// routes holds the routes of the current and the previous address of each frontend.
	routes map[appaddress.RouteKey]appRoute
	// services holds the backends of the Service of each replica group.
	services map[string][]appaddress.Backend
	// sessions holds the Service of the apps of each session.
	sessions map[entity.SessionID]SessionService
	failNext error
}

// SessionService is the Service of the apps of a session.
type SessionService struct {
	// Kernel is the name of the kernel whose Pod it selects.
	Kernel   string
	Backends []appaddress.Backend
}

// NewAppAddresses returns an empty runtime whose replicas are the kernels of kernels.
func NewAppAddresses(kernels *Kernels) *AppAddresses {
	return &AppAddresses{
		kernels: kernels, routes: map[appaddress.RouteKey]appRoute{}, services: map[string][]appaddress.Backend{},
		sessions: map[entity.SessionID]SessionService{},
	}
}

// served reports whether every Service the address sends to has its backend.
func (a *AppAddresses) served(address appaddress.Address) bool {
	if address.Session != nil {
		return hasBackend(a.sessions[address.Session.ID].Backends, address.Backend)
	}
	return !slices.ContainsFunc(address.Groups, func(g appaddress.Group) bool { return !hasBackend(a.services[g.ID.String()], address.Backend) })
}

func hasBackend(backends []appaddress.Backend, id ingressfrontend.BackendID) bool {
	return slices.ContainsFunc(backends, func(b appaddress.Backend) bool { return b.ID == id })
}

// LabelReplica records the labels of a kernel that has a Pod.
func (a *AppAddresses) LabelReplica(_ context.Context, replica appaddress.Replica) (appaddress.Reply, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return appaddress.Reply{}, err
	}
	role, ok := a.kernels.pod(replica.Kernel)
	if !ok {
		if replica.Receiving {
			return appaddress.Reply{}, fmt.Errorf("the Pod of the kernel %s is not there", replica.Kernel)
		}
		return appaddress.Reply{}, nil
	}
	if replica.Receiving && role != sessiontemplate.MainRole {
		return invalidApp("the Pod of the kernel " + replica.Kernel + " is not of a main kernel"), nil
	}
	a.kernels.label(replica)
	return appaddress.Reply{}, nil
}

// SetStatus sets what the cluster says about the route of the frontend.
func (a *AppAddresses) SetStatus(frontend ingressfrontend.FrontendID, status appaddress.Status) error {
	return a.SetRouteStatus(appaddress.RouteKey{Frontend: frontend}, status)
}

// Address returns the address written for the frontend, false when it has no route.
func (a *AppAddresses) Address(frontend ingressfrontend.FrontendID) (appaddress.Address, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cur, ok := a.routes[appaddress.RouteKey{Frontend: frontend}]
	return cloneAddress(cur.address), ok
}

// PreviousAddress returns the address written as the previous one of the frontend, false when it
// has no such route.
func (a *AppAddresses) PreviousAddress(frontend ingressfrontend.FrontendID) (appaddress.Address, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cur, ok := a.routes[appaddress.RouteKey{Frontend: frontend, Previous: true}]
	return cloneAddress(cur.address), ok
}

// Service returns the backends of the Service of the replica group, false when it has none.
func (a *AppAddresses) Service(group appaddress.Group) ([]appaddress.Backend, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	backends, ok := a.services[group.ID.String()]
	return cloneBackends(backends), ok
}

// SessionService returns the Service of the apps of the session, false when it has none.
func (a *AppAddresses) SessionService(session entity.SessionID) (SessionService, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	service, ok := a.sessions[session]
	service.Backends = cloneBackends(service.Backends)
	return service, ok
}

// Replica returns the labels of the Pod of the kernel, false when it has no Pod or no label.
func (a *AppAddresses) Replica(kernel string) (appaddress.Replica, bool) {
	return a.kernels.labels(kernel)
}

// FailNext makes the next call fail with err.
func (a *AppAddresses) FailNext(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.failNext = err
}

func (a *AppAddresses) takeFailure() error {
	err := a.failNext
	a.failNext = nil
	return err
}

func invalidApp(message string) appaddress.Reply {
	return appaddress.Reply{Rejected: true, Code: codeInvalid, Message: message}
}

// sameRoute reports whether the two addresses of a frontend make the same HTTPRoute. A change
// of the backends or of the main kernel of a session changes the Services alone.
func sameRoute(a, b appaddress.Address) bool {
	return sessionOf(a) == sessionOf(b) && a.Gateway == b.Gateway && a.Hostname == b.Hostname && a.Backend == b.Backend &&
		slices.Equal(a.Groups, b.Groups) && slices.Equal(a.AllowedOrigins, b.AllowedOrigins)
}

// sessionOf is the session of the address, the zero id for a deployment.
func sessionOf(address appaddress.Address) entity.SessionID {
	if address.Session == nil {
		return entity.SessionID{}
	}
	return address.Session.ID
}

// cloneAddress copies the address so that a caller does not change what is recorded.
func cloneAddress(address appaddress.Address) appaddress.Address {
	address.Backends = cloneBackends(address.Backends)
	address.Groups = slices.Clone(address.Groups)
	address.AllowedOrigins = slices.Clone(address.AllowedOrigins)
	if address.Session != nil {
		address.Session = new(*address.Session)
	}
	return address
}

func cloneBackends(backends []appaddress.Backend) []appaddress.Backend {
	backends = slices.Clone(backends)
	for i, b := range backends {
		if b.Port != nil {
			backends[i].Port = new(*b.Port)
		}
	}
	return backends
}
