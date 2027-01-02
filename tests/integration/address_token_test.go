//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const (
	// addressAppBody is what the app of the default image answers on addressAppPort.
	addressAppBody = "main1 8000"
	// addressDeniedCode is the error code of a request the access check of an address refuses.
	addressDeniedCode = "auth_authorize_app_unauthorized"
)

// accessToken is a token as both protocols answer its issue.
type accessToken struct {
	AccessToken struct {
		ID string `json:"id"`
	} `json:"access_token"`
	Token string `json:"token"`
}

func (a accessToken) header() http.Header {
	return bearerHeader(a.Token)
}

func bearerHeader(token string) http.Header {
	return http.Header{"Authorization": {"Bearer " + token}}
}

// tokenAPI makes the access token calls of one phase with one protocol.
type tokenAPI struct {
	c        Caller
	protocol Protocol
}

func TestAppAddressIssueToken(t *testing.T) {
	runSessionScenario(t, "app-address.issue-token", func(t *testing.T, s *Scenario, protocol Protocol) {
		address := s.Address(t, AddressSetAuth)
		api := tokenAPI{c: s.Call(PhaseScenario), protocol: protocol}
		var issued accessToken
		made := createAuthSessionAddress(t, s, address, func(t *testing.T, made sessionAddress) http.Header {
			issued = issueToken(t, s, api, made.ingressID)
			return issued.header()
		})

		requireAppAnswer(t, address, made.subdomain, issued.header())

		// The text of the token is in the answer of its issue only.
		_, secret, _ := strings.Cut(issued.Token, ".")
		got, err := api.read(t.Context(), issued.AccessToken.ID)
		if err != nil {
			t.Fatal(err)
		}
		found, err := api.search(t.Context(), made)
		if err != nil {
			t.Fatal(err)
		}
		for name, answer := range map[string]json.RawMessage{"get": got, "search": found} {
			if !strings.Contains(string(answer), issued.AccessToken.ID) {
				t.Errorf("the answer of the %s does not hold the token %s", name, issued.AccessToken.ID)
			}
			if strings.Contains(string(answer), secret) {
				t.Errorf("the answer of the %s holds the text of the token", name)
			}
		}
	})
}

func TestAppAddressDenyWithoutToken(t *testing.T) {
	runSessionScenario(t, "app-address.deny-without-token", func(t *testing.T, s *Scenario, protocol Protocol) {
		address := s.Address(t, AddressSetAuth)
		var issued accessToken
		made := createAuthSessionAddress(t, s, address, func(t *testing.T, made sessionAddress) http.Header {
			issued = issueToken(t, s, tokenAPI{c: s.Call(PhaseScenario), protocol: protocol}, made.ingressID)
			return issued.header()
		})
		// The address is applied, so that a refusal below is that of the access check.
		requireAppAnswer(t, address, made.subdomain, issued.header())

		requireDenied(t, address, made.subdomain, nil)
		// Both have the form of a token: an id of no token, and that of the issued one, each with
		// another secret.
		requireDenied(t, address, made.subdomain, bearerHeader(uuid.Must(uuid.NewV7()).String()+"."+rand.Text()))
		requireDenied(t, address, made.subdomain, bearerHeader(issued.AccessToken.ID+"."+rand.Text()))
	})
}

func TestAppAddressDeleteToken(t *testing.T) {
	runSessionScenario(t, "app-address.delete-token", func(t *testing.T, s *Scenario, protocol Protocol) {
		address := s.Address(t, AddressSetAuth)
		setup := tokenAPI{c: s.Call(PhaseSetup), protocol: ProtocolREST}
		var deleted, kept accessToken
		made := createAuthSessionAddress(t, s, address, func(t *testing.T, made sessionAddress) http.Header {
			deleted = issueToken(t, s, setup, made.ingressID)
			kept = issueToken(t, s, setup, made.ingressID)
			return deleted.header()
		})
		requireAppAnswer(t, address, made.subdomain, deleted.header())
		requireAppAnswer(t, address, made.subdomain, kept.header())

		api := tokenAPI{c: s.Call(PhaseScenario), protocol: protocol}
		if err := api.purge(t.Context(), deleted.AccessToken.ID); err != nil {
			t.Fatal(err)
		}

		// One request with no wait: the delete of a token applies at once.
		requireDenied(t, address, made.subdomain, deleted.header())
		requireAppAnswer(t, address, made.subdomain, kept.header())
	})
}

// createAuthSessionAddress is createSessionAddress in the authenticated group of the domain of
// address. The cleanup purges the tokens of the ingress before it terminates the session.
func createAuthSessionAddress(t *testing.T, s *Scenario, address *Address, authorize func(*testing.T, sessionAddress) http.Header) sessionAddress {
	t.Helper()
	group := ingressGatewayGroupOfDomain(t, s.Call(PhaseSetup), address.Domain())
	return createSessionAddress(t, s, sessionAddressSpec{address: address, groupID: group, authorize: func(t *testing.T, made sessionAddress) http.Header {
		t.Helper()
		// Registered before the issues: the server may issue a token and the response be lost.
		Cleanup(t, func(ctx context.Context) error {
			return purgeTokens(ctx, s.Call(PhaseCleanup), made.ingressID)
		})
		return authorize(t, made)
	}})
}

// issueToken issues a token of the ingress and keeps its text out of the errors.
func issueToken(t *testing.T, s *Scenario, api tokenAPI, ingressID string) accessToken {
	t.Helper()
	got, err := api.issue(t.Context(), ingressID)
	s.Secret(got.Token)
	_, secret, _ := strings.Cut(got.Token, ".")
	s.Secret(secret)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken.ID == "" || secret == "" {
		t.Fatalf("the issue answered no id or no token of the form <id>.<secret>, id %q", got.AccessToken.ID)
	}
	return got
}

// purgeTokens purges every token of the ingress, which is of a session of this run.
func purgeTokens(ctx context.Context, c Caller, ingressID string) error {
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	route := Route{Method: http.MethodPost, Path: "/v2/ingresses/{ingress_id}/access-tokens/search", Args: []string{ingressID}}
	if err := c.REST(ctx, route, map[string]any{}, &page); err != nil {
		return err
	}
	api := tokenAPI{c: c, protocol: ProtocolREST}
	var err error
	for _, token := range page.Items {
		err = errors.Join(err, api.purge(ctx, token.ID))
	}
	return err
}

// requireAppAnswer fails the test unless one request with the header reaches the app.
func requireAppAnswer(t *testing.T, address *Address, subdomain string, header http.Header) {
	t.Helper()
	res, err := address.Get(t.Context(), subdomain, "/", header)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusOK || strings.TrimSpace(string(res.Body)) != addressAppBody {
		t.Fatalf("answer = %s, want status %d, body %q", describeAnswer(res, nil), http.StatusOK, addressAppBody)
	}
}

// requireDenied fails the test unless the access check refuses one request with the header.
func requireDenied(t *testing.T, address *Address, subdomain string, header http.Header) {
	t.Helper()
	res, err := address.Get(t.Context(), subdomain, "/", header)
	if err != nil {
		t.Fatal(err)
	}
	code := problemOf(res.Body).ErrorCode
	if res.Status != http.StatusUnauthorized || code != addressDeniedCode || strings.Contains(string(res.Body), addressAppBody) {
		t.Errorf("answer = %s, want status %d, error code %q", describeAnswer(res, nil), http.StatusUnauthorized, addressDeniedCode)
	}
}

func (a tokenAPI) issue(ctx context.Context, ingressID string) (accessToken, error) {
	var got accessToken
	var err error
	switch a.protocol {
	case ProtocolGraphQL:
		err = a.c.GraphQL(ctx, Operation{
			Field: "createIngressAccessToken",
			Query: `mutation($ingressId: UUID!, $input: CreateIngressAccessTokenInput!) { ` +
				`createIngressAccessToken(ingressId: $ingressId, input: $input) { token access_token: accessToken { id: fieldId } } }`,
			Variables: map[string]any{"ingressId": ingressID, "input": map[string]any{}},
		}, &got)
	case ProtocolREST:
		route := Route{Method: http.MethodPost, Path: "/v2/ingresses/{ingress_id}/access-tokens", Args: []string{ingressID}}
		err = a.c.REST(ctx, route, map[string]any{}, &got)
	}
	return got, err
}

// read returns the whole answer of the get of a token.
func (a tokenAPI) read(ctx context.Context, id string) (json.RawMessage, error) {
	var got json.RawMessage
	var err error
	switch a.protocol {
	case ProtocolGraphQL:
		err = a.c.GraphQL(ctx, Operation{
			Field:     "ingressAccessToken",
			Query:     `query($id: UUID!) { ingressAccessToken(id: $id) { fieldId ingressId userId expiresAt createdAt } }`,
			Variables: map[string]any{"id": id},
		}, &got)
	case ProtocolREST:
		route := Route{Method: http.MethodGet, Path: "/v2/ingress-access-tokens/{ingress_access_token_id}", Args: []string{id}}
		err = a.c.REST(ctx, route, nil, &got)
	}
	return got, err
}

// search returns the whole answer of the search of the tokens of the ingress of the address.
func (a tokenAPI) search(ctx context.Context, of sessionAddress) (json.RawMessage, error) {
	var got json.RawMessage
	var err error
	switch a.protocol {
	case ProtocolGraphQL:
		err = a.c.GraphQL(ctx, Operation{
			Field: "ingress",
			Query: `query($id: UUID!) { ingress(id: $id) { accessTokens { totalCount ` +
				`items { fieldId ingressId userId expiresAt createdAt } } } }`,
			Variables: map[string]any{"id": of.ingressID},
		}, &got)
	case ProtocolREST:
		route := Route{Method: http.MethodPost, Path: "/v2/ingresses/{ingress_id}/access-tokens/search", Args: []string{of.ingressID}}
		err = a.c.REST(ctx, route, map[string]any{}, &got)
	}
	return got, err
}

func (a tokenAPI) purge(ctx context.Context, id string) error {
	var err error
	switch a.protocol {
	case ProtocolGraphQL:
		err = a.c.GraphQL(ctx, Operation{
			Field:     "purgeIngressAccessToken",
			Query:     `mutation($id: UUID!) { purgeIngressAccessToken(id: $id) { fieldId } }`,
			Variables: map[string]any{"id": id},
		}, nil)
	case ProtocolREST:
		route := Route{Method: http.MethodPost, Path: "/v2/ingress-access-tokens/{ingress_access_token_id}/purge", Args: []string{id}}
		err = a.c.REST(ctx, route, map[string]any{}, nil)
	}
	return err
}
