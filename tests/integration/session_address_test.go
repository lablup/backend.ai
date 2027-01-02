//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	// addressAppPort is a preopen port on which the default image answers a session with
	// runs_image_command.
	addressAppPort = 8000

	addressReadyTimeout   = 2 * time.Minute
	addressMoveTimeout    = 2 * time.Minute
	addressReleaseTimeout = 3 * time.Minute
	addressProbeInterval  = 100 * time.Millisecond

	addressBodyShown = 200

	frontendApplied = "applied"
)

// sessionAddress is the address of a running session.
type sessionAddress struct {
	sessionID  string
	frontendID string
	ingressID  string
	subdomain  string
}

// sessionAddressSpec is what the address of a session is made of.
type sessionAddressSpec struct {
	// address calls the domain of the group.
	address *Address
	groupID string
	// authorize returns the header of the requests that wait for the address, once the address is
	// made. nil adds none.
	authorize func(*testing.T, sessionAddress) http.Header
}

// addressCall is what a request of the address of a session sends.
type addressCall struct {
	subdomain string
	// header is nil to add none.
	header http.Header
}

// scenarioFrontend is an ingress frontend as both protocols answer it. The values of the enums are
// in lower case.
type scenarioFrontend struct {
	ID              string `json:"id"`
	State           string `json:"state"`
	GroupID         string `json:"ingress_gateway_group_id"`
	IngressID       string `json:"ingress_id"`
	PreviousAddress *struct {
		Subdomain string `json:"subdomain"`
	} `json:"previous_address"`
}

// frontendAPI makes the ingress frontend calls of one phase with one protocol.
type frontendAPI struct {
	c        Caller
	protocol Protocol
}

func TestAppAddressMove(t *testing.T) {
	runSessionScenario(t, "app-address.move", func(t *testing.T, s *Scenario, protocol Protocol) {
		from, to := s.Address(t, AddressSetA), s.Address(t, AddressSetB)
		setup := s.Call(PhaseSetup)
		fromGroup := ingressGatewayGroupOfDomain(t, setup, from.Domain())
		toGroup := ingressGatewayGroupOfDomain(t, setup, to.Domain())
		made := createSessionAddress(t, s, sessionAddressSpec{address: from, groupID: fromGroup})
		api := frontendAPI{c: s.Call(PhaseScenario), protocol: protocol}

		moveUnderRequests(t, addressMove{from: from, to: to, subdomain: made.subdomain, move: func(ctx context.Context) error {
			return api.move(ctx, made.frontendID, toGroup)
		}})

		got := awaitMovedFrontend(t, api, made.frontendID)
		if got.GroupID != toGroup {
			t.Errorf("ingress gateway group of the frontend = %q, want %q", got.GroupID, toGroup)
		}
		call := addressCall{subdomain: made.subdomain}
		awaitAddressStatus(t, from, call, http.StatusNotFound)
		if res, err := to.Get(t.Context(), made.subdomain, "/", nil); err != nil || res.Status != http.StatusOK {
			t.Errorf("the new address after the previous one closed: %s", describeAnswer(res, err))
		}
	})
}

// ingressGatewayGroup is what the scenarios read of an ingress gateway group.
type ingressGatewayGroup struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	WildcardDomain string `json:"wildcard_domain"`
}

// ingressGatewayGroupOfDomain returns the id of the ingress gateway group of the wildcard domain.
func ingressGatewayGroupOfDomain(t *testing.T, c Caller, domain string) string {
	t.Helper()
	want := fmt.Sprintf("wildcard domain %q", domain)
	return findIngressGatewayGroup(t, c, want, func(g ingressGatewayGroup) bool { return g.WildcardDomain == domain }).ID
}

// findIngressGatewayGroup returns the first ingress gateway group that matches. want tells what is
// looked for in the failure.
func findIngressGatewayGroup(t *testing.T, c Caller, want string, match func(ingressGatewayGroup) bool) ingressGatewayGroup {
	t.Helper()
	const pageSize = 100
	for offset := 0; ; offset += pageSize {
		var page struct {
			Items      []ingressGatewayGroup `json:"items"`
			TotalCount int                   `json:"total_count"`
		}
		route := Route{Method: http.MethodPost, Path: "/v2/ingress-gateway-groups/search"}
		if err := c.REST(t.Context(), route, map[string]any{"limit": pageSize, "offset": offset}, &page); err != nil {
			t.Fatal(err)
		}
		for _, group := range page.Items {
			if match(group) {
				return group
			}
		}
		if offset+pageSize >= page.TotalCount {
			t.Fatalf("no ingress gateway group has the %s among %d", want, page.TotalCount)
		}
	}
}

// createSessionAddress prepares a running session with one address that answers 200. The cleanup
// terminates the session and waits until its ingress frontend is removed.
func createSessionAddress(t *testing.T, s *Scenario, spec sessionAddressSpec) sessionAddress {
	t.Helper()
	name := s.Name("it-ses-addr")
	made := sessionAddress{subdomain: s.Name("it-addr")}
	// Registered before the create of the session, so that it runs after its termination.
	Cleanup(t, func(ctx context.Context) error {
		return awaitReleasedAddresses(ctx, s.Call(PhaseCleanup), made.sessionID, name)
	})
	setup := sessionAPI{c: s.Call(PhaseSetup), protocol: ProtocolREST}
	app := strconv.Itoa(addressAppPort)
	made.sessionID = createSession(t, s, setup, sessionSpec{name: name, sessionType: sessionTypeInteractive, restFields: map[string]any{
		"preopen_ports":      []int{addressAppPort},
		"runs_image_command": true,
		"ingress_frontends": []map[string]any{
			{"app_name": app, "ingress_gateway_group_id": spec.groupID, "subdomain": made.subdomain},
		},
	}})
	awaitRunningSession(t, setup, made.sessionID)
	frontends, err := sessionFrontends(t.Context(), setup.c, made.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(frontends) != 1 {
		t.Fatalf("ingress frontends of the session = %+v, want 1", frontends)
	}
	made.frontendID, made.ingressID = frontends[0].ID, frontends[0].IngressID
	call := addressCall{subdomain: made.subdomain}
	if spec.authorize != nil {
		call.header = spec.authorize(t, made)
	}
	awaitAddressStatus(t, spec.address, call, http.StatusOK)
	return made
}

func sessionFrontends(ctx context.Context, c Caller, sessionID string) ([]scenarioFrontend, error) {
	var page struct {
		Items []scenarioFrontend `json:"items"`
	}
	route := sessionRoute(http.MethodPost, sessionID, "/ingress-frontends/search")
	err := c.REST(ctx, route, map[string]any{}, &page)
	return page.Items, err
}

// awaitReleasedAddresses waits until the ended session has no ingress frontend, which the worker
// removes about a minute after the end. A purge of a frontend waits the same time. Without an id it
// looks for the session of the name.
func awaitReleasedAddresses(ctx context.Context, c Caller, sessionID, name string) error {
	ids := []string{sessionID}
	if sessionID == "" {
		found, err := c.IDsByName(ctx, "/v2/sessions/my/search", name)
		if err != nil {
			return err
		}
		ids = found
	}
	ctx, cancel := context.WithTimeout(ctx, addressReleaseTimeout)
	defer cancel()
	for _, id := range ids {
		var last []scenarioFrontend
		err := Wait(ctx, func(ctx context.Context) (bool, error) {
			got, err := sessionFrontends(ctx, c, id)
			if err != nil {
				return false, err
			}
			last = got
			return len(got) == 0, nil
		})
		if err != nil {
			return fmt.Errorf("ingress frontends %+v of the session %s remain: %w", last, id, err)
		}
	}
	return nil
}

// describeAnswer tells what a request of an address got.
func describeAnswer(res AddressResponse, err error) string {
	if err != nil {
		return err.Error()
	}
	body := strings.TrimSpace(string(res.Body))
	if len(body) > addressBodyShown {
		body = body[:addressBodyShown]
	}
	return fmt.Sprintf("status %d, body %q", res.Status, body)
}

// awaitAddressStatus requests the address until it answers the status.
func awaitAddressStatus(t *testing.T, address *Address, call addressCall, status int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), addressReadyTimeout)
	defer cancel()
	last := "no request"
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		res, err := address.Get(ctx, call.subdomain, "/", call.header)
		// A request cut off by the end of the wait does not replace the answer before it.
		if ctx.Err() == nil {
			last = describeAnswer(res, err)
		}
		return err == nil && res.Status == status, nil
	})
	if err != nil {
		t.Fatalf("%s.%s did not answer %d, last: %s: %v", call.subdomain, address.Domain(), status, last, err)
	}
}

// addressMove is a move of an address to another domain under the same subdomain.
type addressMove struct {
	from, to  *Address
	subdomain string
	move      func(context.Context) error
}

// moveUnderRequests moves the address and requests the previous one until the new one answers 200.
// A closed previous address answers 404, so another answer than 200 and 404, or no answer, fails
// the test. On a 404, a request of the new address started after it decides: another answer than
// 200 is an outage and fails the test. A 200 leaves it open whether both were closed in between, so
// it is logged and ends the move. The wait of a round is before the request of the new address, so
// that the previous one is requested right after it.
func moveUnderRequests(t *testing.T, m addressMove) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), addressMoveTimeout)
	defer cancel()
	tick := time.NewTicker(addressProbeInterval)
	defer tick.Stop()

	var moveErr error
	moved := make(chan struct{})
	started := false
	// The request is canceled and over before the cleanups start.
	defer func() {
		cancel()
		if started {
			<-moved
		}
	}()
	awaitMoveRequest := func() {
		t.Helper()
		<-moved
		if moveErr != nil {
			t.Fatal(moveErr)
		}
	}
	last := "no request"
	for call := 1; ; call++ {
		res, err := m.from.Get(ctx, m.subdomain, "/", nil)
		if ctx.Err() != nil {
			t.Fatalf("the new address did not answer 200 in %s, last: %s", addressMoveTimeout, last)
		}
		if err != nil || res.Status != http.StatusOK {
			newRes, newErr := m.to.Get(ctx, m.subdomain, "/", nil)
			closed := err == nil && res.Status == http.StatusNotFound
			if !started || !closed || newErr != nil || newRes.Status != http.StatusOK {
				t.Fatalf("request %d of the previous address: %s; the new address before it: %s; right after it: %s",
					call, describeAnswer(res, err), last, describeAnswer(newRes, newErr))
			}
			awaitMoveRequest()
			t.Logf("not judged: request %d of the previous address: %s; the new address right after it: %s",
				call, describeAnswer(res, err), describeAnswer(newRes, newErr))
			return
		}
		// The first request of the previous address is before the move.
		if !started {
			started = true
			go func() {
				defer close(moved)
				moveErr = m.move(ctx)
			}()
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the new address did not answer 200 in %s, last: %s", addressMoveTimeout, last)
		case <-tick.C:
		}
		res, err = m.to.Get(ctx, m.subdomain, "/", nil)
		last = describeAnswer(res, err)
		if err == nil && res.Status == http.StatusOK {
			awaitMoveRequest()
			t.Logf("the previous address answered 200 to %d requests until the new one answered", call)
			return
		}
		select {
		case <-moved:
			awaitMoveRequest()
		default:
		}
	}
}

// awaitMovedFrontend reads the frontend until it is applied with no previous address.
func awaitMovedFrontend(t *testing.T, api frontendAPI, id string) scenarioFrontend {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), addressReadyTimeout)
	defer cancel()
	var last scenarioFrontend
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := api.read(ctx, id)
		if err != nil {
			return false, err
		}
		last = got
		return got.State == frontendApplied && got.PreviousAddress == nil, nil
	})
	if err != nil {
		previous := "none"
		if last.PreviousAddress != nil {
			previous = last.PreviousAddress.Subdomain
		}
		t.Fatalf("ingress frontend %s, last state %q, previous address %s: %v", id, last.State, previous, err)
	}
	return last
}

func (a frontendAPI) read(ctx context.Context, id string) (scenarioFrontend, error) {
	var got scenarioFrontend
	var err error
	switch a.protocol {
	case ProtocolGraphQL:
		err = a.c.GraphQL(ctx, Operation{
			Field: "ingressFrontend",
			Query: `query($id: UUID!) { ingressFrontend(id: $id) { state ` +
				`ingress_gateway_group_id: ingressGatewayGroupId previous_address: previousAddress { subdomain } } }`,
			Variables: map[string]any{"id": id},
		}, &got)
		got.ID, got.State = id, strings.ToLower(got.State)
	case ProtocolREST:
		route := Route{Method: http.MethodGet, Path: "/v2/ingress-frontends/{ingress_frontend_id}", Args: []string{id}}
		err = a.c.REST(ctx, route, nil, &got)
	}
	return got, err
}

// move moves the frontend to the group and keeps its subdomain.
func (a frontendAPI) move(ctx context.Context, id, groupID string) error {
	var err error
	switch a.protocol {
	case ProtocolGraphQL:
		err = a.c.GraphQL(ctx, Operation{
			Field:     "moveIngressFrontend",
			Query:     `mutation($id: UUID!, $input: MoveIngressFrontendInput!) { moveIngressFrontend(id: $id, input: $input) { state } }`,
			Variables: map[string]any{"id": id, "input": map[string]any{"ingressGatewayGroupId": groupID}},
		}, nil)
	case ProtocolREST:
		route := Route{Method: http.MethodPost, Path: "/v2/ingress-frontends/{ingress_frontend_id}/move", Args: []string{id}}
		err = a.c.REST(ctx, route, map[string]any{"ingress_gateway_group_id": groupID}, nil)
	}
	return err
}
