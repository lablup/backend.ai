//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	addressHTTPSPort     = 443
	addressPurposePublic = "public"
)

// frontendView is what a screen shows of an ingress frontend. The values of the enums are in
// lower case.
type frontendView struct {
	ID         string `json:"id"`
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	TargetPort int    `json:"target_port"`
	GroupID    string `json:"ingress_gateway_group_id"`
	GroupName  string `json:"ingress_gateway_group_name"`
	Purpose    string `json:"ingress_gateway_group_purpose"`
	Subdomain  string `json:"subdomain"`
	Port       int    `json:"port"`
	URL        string `json:"url"`
	State      string `json:"state"`
}

func TestAppAddressView(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "app-address.view", protocol, func(t *testing.T, s *Scenario) {
				address := s.Address(t, AddressSetA)
				setup := s.Call(PhaseSetup)
				group := ingressGatewayGroupOfDomain(t, setup, address.Domain())
				revision := servingRevision{body: s.Name("it-view"), healthPath: servingHealthPath}
				made := createAddressedDeployment(t, s, addressedDeploymentSpec{
					address: address, groupID: group, revision: revision, replicas: 1,
				})

				checked := deploymentTarget{s.Call(PhaseScenario), protocol, made.id}
				views, err := checked.frontendViews(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if len(views) != 1 {
					t.Fatalf("ingress frontends of the deployment = %+v, want 1", views)
				}
				got := views[0]
				groupName := findIngressGatewayGroup(t, setup, fmt.Sprintf("id %q", group), func(g ingressGatewayGroup) bool { return g.ID == group }).Name
				want := frontendView{
					ID: made.frontendID, EntityType: "deployment", EntityID: made.id, TargetPort: addressAppPort,
					GroupID: group, GroupName: groupName, Purpose: addressPurposePublic,
					Subdomain: made.subdomain, Port: addressHTTPSPort,
					URL: "https://" + made.subdomain + "." + address.Domain(), State: frontendApplied,
				}
				if got != want {
					t.Errorf("ingress frontend = %+v, want %+v", got, want)
				}

				// The request goes to the address as it was read.
				read, err := url.Parse(got.URL)
				if err != nil {
					t.Fatal(err)
				}
				subdomain, ok := strings.CutSuffix(read.Hostname(), "."+address.Domain())
				if read.Scheme != "https" || !ok {
					t.Fatalf("url = %q, want an https address of %q", got.URL, address.Domain())
				}
				res, err := address.Get(t.Context(), subdomain, read.Path, nil)
				if !answersBody(res, err, revision.body) {
					t.Errorf("%s: %s, want %d %q", got.URL, describeAnswer(res, err), http.StatusOK, revision.body)
				}
			})
		})
	}
}

func (d deploymentTarget) frontendViews(ctx context.Context) ([]frontendView, error) {
	var items []frontendView
	var err error
	if d.protocol == ProtocolGraphQL {
		var got struct {
			Frontends struct {
				Items []frontendView `json:"items"`
			} `json:"ingressFrontends"`
		}
		err = d.c.GraphQL(ctx, Operation{
			Field: "deployment",
			Query: `query($id: UUID!) { deployment(id: $id) { ingressFrontends { items { ` +
				`id: fieldId entity_type: entityType entity_id: entityId target_port: targetPort ` +
				`ingress_gateway_group_id: ingressGatewayGroupId ingress_gateway_group_name: ingressGatewayGroupName ` +
				`ingress_gateway_group_purpose: ingressGatewayGroupPurpose subdomain port url state } } } }`,
			Variables: map[string]any{"id": d.id},
		}, &got)
		items = got.Frontends.Items
	} else {
		var got struct {
			Items []frontendView `json:"items"`
		}
		route := Route{Method: http.MethodPost, Path: "/v2/deployments/{deployment_id}/ingress-frontends/search", Args: []string{d.id}}
		err = d.c.REST(ctx, route, map[string]any{}, &got)
		items = got.Items
	}
	for i := range items {
		items[i].State, items[i].Purpose = strings.ToLower(items[i].State), strings.ToLower(items[i].Purpose)
	}
	return items, err
}
