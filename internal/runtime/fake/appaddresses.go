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

// appRoute is what the runtime holds of one frontend.
type appRoute struct {
	address appaddress.Address
	status  appaddress.Status
}

// AppAddresses is the fake runtime of app addresses. Build it with NewAppAddresses.
type AppAddresses struct {
	kernels *Kernels

	mu     sync.Mutex
	routes map[ingressfrontend.FrontendID]appRoute
	// previous holds the route of the previous address of each frontend.
	previous map[ingressfrontend.FrontendID]appaddress.Address
	// previousStatus holds what SetRouteStatus said of a route of a previous address.
	previousStatus map[ingressfrontend.FrontendID]appaddress.Status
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
		kernels: kernels, routes: map[ingressfrontend.FrontendID]appRoute{},
		previous: map[ingressfrontend.FrontendID]appaddress.Address{}, services: map[string][]appaddress.Backend{},
		sessions: map[entity.SessionID]SessionService{}, previousStatus: map[ingressfrontend.FrontendID]appaddress.Status{},
	}
}

// ApplyAppAddress records the Services of the groups or of the session and the route of the frontend. A route that
// changes is pending again.
func (a *AppAddresses) ApplyAppAddress(_ context.Context, address appaddress.Address) (appaddress.Reply, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return appaddress.Reply{}, err
	}
	if address.Hostname == "" || (len(address.Groups) == 0) == (address.Session == nil) {
		return invalidApp("the address has no hostname, or not one of replica groups and a session"), nil
	}
	// A Pod of a session has no port by a name, so a backend with no port would reach nothing.
	if address.Session != nil && slices.ContainsFunc(address.Backends, func(b appaddress.Backend) bool { return b.Port == nil }) {
		return invalidApp("a backend of the session has no port"), nil
	}
	if address.Session != nil && address.Session.Kernel == "" {
		return invalidApp("the session of the address has no main kernel"), nil
	}
	if !hasBackend(address.Backends, address.Backend) {
		return invalidApp("the backend of the frontend is not one of the address"), nil
	}
	address = cloneAddress(address)
	for _, g := range address.Groups {
		a.services[g.ID.String()] = address.Backends
	}
	if s := address.Session; s != nil {
		a.sessions[s.ID] = SessionService{Kernel: s.Kernel, Backends: address.Backends}
	}
	if address.Previous {
		a.previous[address.Frontend] = address
		return appaddress.Reply{}, nil
	}
	status := appaddress.Status{State: appaddress.StatePending, Reason: "not accepted yet"}
	if cur, ok := a.routes[address.Frontend]; ok && sameRoute(cur.address, address) {
		status = cur.status
	}
	a.routes[address.Frontend] = appRoute{address: address, status: status}
	return appaddress.Reply{}, nil
}

// DeleteAppRoute forgets the routes of the frontend.
func (a *AppAddresses) DeleteAppRoute(_ context.Context, frontend ingressfrontend.FrontendID) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return err
	}
	delete(a.routes, frontend)
	delete(a.previous, frontend)
	delete(a.previousStatus, frontend)
	return nil
}

// DeleteAppPreviousRoute forgets the route of the previous address of the frontend.
func (a *AppAddresses) DeleteAppPreviousRoute(_ context.Context, frontend ingressfrontend.FrontendID) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return err
	}
	delete(a.previous, frontend)
	delete(a.previousStatus, frontend)
	return nil
}

// DeleteAppServices forgets the Services of the groups.
func (a *AppAddresses) DeleteAppServices(_ context.Context, groups []appaddress.Group) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return err
	}
	for _, g := range groups {
		delete(a.services, g.ID.String())
	}
	return nil
}

// DeleteSessionAppService forgets the Service of the session.
func (a *AppAddresses) DeleteSessionAppService(_ context.Context, session entity.SessionID) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return err
	}
	delete(a.sessions, session)
	return nil
}

// ObserveAppAddress returns the status of the route of the frontend: pending until SetStatus
// gives another, and pending for an absent one. An applied route whose Service lost the backend is
// refused, as Envoy Gateway answers for a Service or a port that is not there.
func (a *AppAddresses) ObserveAppAddress(_ context.Context, frontend ingressfrontend.FrontendID) (appaddress.Status, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return appaddress.Status{}, err
	}
	cur, ok := a.routes[frontend]
	if !ok {
		return appaddress.Status{State: appaddress.StatePending, Reason: "HTTPRoute is absent"}, nil
	}
	if cur.status.State == appaddress.StateApplied && !a.served(cur.address) {
		return appaddress.Status{State: appaddress.StateRefused, Reason: "a Service has no port of the backend"}, nil
	}
	return cur.status, nil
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
	a.mu.Lock()
	defer a.mu.Unlock()
	cur, ok := a.routes[frontend]
	if !ok {
		return fmt.Errorf("fake runtime: no route of the frontend %s", frontend)
	}
	cur.status = status
	a.routes[frontend] = cur
	return nil
}

// Address returns the address written for the frontend, false when it has no route.
func (a *AppAddresses) Address(frontend ingressfrontend.FrontendID) (appaddress.Address, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cur, ok := a.routes[frontend]
	return cloneAddress(cur.address), ok
}

// PreviousAddress returns the address written as the previous one of the frontend, false when it
// has no such route.
func (a *AppAddresses) PreviousAddress(frontend ingressfrontend.FrontendID) (appaddress.Address, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cur, ok := a.previous[frontend]
	return cloneAddress(cur), ok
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
