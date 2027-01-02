//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// gatewayGroupSelection reads a group with the names of REST.
const gatewayGroupSelection = `id: entityId name purpose network wildcard_domain: wildcardDomain https_ports: httpsPorts ` +
	`tcp_ports: tcpPorts allowed_client_ips: allowedClientIps is_default: isDefault`

// scenarioGatewayGroup is an ingress gateway group as both protocols answer it. The values of the
// enums are in lower case.
type scenarioGatewayGroup struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Purpose          string   `json:"purpose"`
	Network          string   `json:"network"`
	WildcardDomain   string   `json:"wildcard_domain"`
	HTTPSPorts       []int    `json:"https_ports"`
	TCPPorts         []int    `json:"tcp_ports"`
	AllowedClientIPs []string `json:"allowed_client_ips"`
	IsDefault        bool     `json:"is_default"`
}

// gatewayGroupAPI makes the ingress gateway group calls of one phase with one protocol.
type gatewayGroupAPI struct {
	c        Caller
	protocol Protocol
}

// gatewayGroupHolder is a domain or a project that may be allowed to use a group.
type gatewayGroupHolder struct {
	// kind is `domain` or `project`.
	kind string
	id   string
}

func TestIngressGatewayGroupCreate(t *testing.T) {
	runSessionScenario(t, "ingress-gateway-group.create", func(t *testing.T, s *Scenario, protocol Protocol) {
		ctx, setup := t.Context(), s.Call(PhaseSetup)
		projectID, err := setup.ProjectID(ctx)
		if err != nil {
			t.Fatal(err)
		}
		domainID := readProject(t, projectAPI{c: setup, protocol: ProtocolREST}, projectID).DomainID
		api := gatewayGroupAPI{c: s.Call(PhaseScenario), protocol: protocol}

		name := s.Name("it-igg")
		want := scenarioGatewayGroup{
			Name: name, Purpose: "public", Network: "external", WildcardDomain: name + ".example.test",
			HTTPSPorts: []int{8443}, TCPPorts: []int{2222}, AllowedClientIPs: []string{"10.0.0.0/8"},
		}
		want.ID = createGatewayGroup(t, s, api, want)
		got, err := api.read(ctx, want.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ingress gateway group = %+v, want %+v", got, want)
		}

		linkGatewayGroup(t, s, api, gatewayGroupHolder{kind: "domain", id: domainID}, want.ID)
		linkGatewayGroup(t, s, api, gatewayGroupHolder{kind: "project", id: projectID}, want.ID)
		// Both lists need the two links alone, no ingress gateway of the group.
		for _, list := range []string{"allowed", "usable"} {
			ids, err := api.ofProject(ctx, list, projectID, name)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(ids, []string{want.ID}) {
				t.Errorf("%s ingress gateway groups of the project named %s = %q, want %q", list, name, ids, want.ID)
			}
		}
	})
}

// createGatewayGroup creates a group that the cleanup purges.
func createGatewayGroup(t *testing.T, s *Scenario, api gatewayGroupAPI, values scenarioGatewayGroup) string {
	t.Helper()
	var id string
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		c := s.Call(PhaseCleanup)
		ids := []string{id}
		if id == "" {
			found, err := c.IDsByName(ctx, "/v2/ingress-gateway-groups/search", values.Name)
			if err != nil {
				return err
			}
			ids = found
		}
		var err error
		for _, found := range ids {
			route := Route{Method: http.MethodPost, Path: "/v2/ingress-gateway-groups/{ingress_gateway_group_id}/purge", Args: []string{found}}
			err = errors.Join(err, c.REST(ctx, route, nil, nil))
		}
		return err
	})
	id, err := api.create(t.Context(), values)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// linkGatewayGroup allows the holder to use the group, which the cleanup undoes.
func linkGatewayGroup(t *testing.T, s *Scenario, api gatewayGroupAPI, holder gatewayGroupHolder, groupID string) {
	t.Helper()
	Cleanup(t, func(ctx context.Context) error {
		route := Route{Method: http.MethodPost, Path: "/v2/" + holder.kind + "-ingress-gateway-groups/unlink"}
		in := map[string]any{holder.kind + "_id": holder.id, "ingress_gateway_group_id": groupID}
		err := s.Call(PhaseCleanup).REST(ctx, route, in, nil)
		// The link request may have failed.
		if call, ok := errors.AsType[*CallError](err); ok && call.Status == http.StatusNotFound {
			return nil
		}
		return err
	})
	if err := api.link(t.Context(), holder, groupID); err != nil {
		t.Fatal(err)
	}
}

func (a gatewayGroupAPI) create(ctx context.Context, values scenarioGatewayGroup) (string, error) {
	var created scenarioGatewayGroup
	if a.protocol == ProtocolREST {
		in := map[string]any{
			"name": values.Name, "purpose": values.Purpose, "network": values.Network,
			"wildcard_domain": values.WildcardDomain, "https_ports": values.HTTPSPorts, "tcp_ports": values.TCPPorts,
			"allowed_client_ips": values.AllowedClientIPs,
		}
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/ingress-gateway-groups"}, in, &created)
		return created.ID, err
	}
	in := map[string]any{
		"name": values.Name, "purpose": strings.ToUpper(values.Purpose), "network": strings.ToUpper(values.Network),
		"wildcardDomain": values.WildcardDomain, "httpsPorts": values.HTTPSPorts, "tcpPorts": values.TCPPorts,
		"allowedClientIps": values.AllowedClientIPs,
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "adminCreateIngressGatewayGroup",
		Query:     `mutation($input: CreateIngressGatewayGroupInput!) { adminCreateIngressGatewayGroup(input: $input) { id: entityId } }`,
		Variables: map[string]any{"input": in},
	}, &created)
	return created.ID, err
}

func (a gatewayGroupAPI) read(ctx context.Context, id string) (scenarioGatewayGroup, error) {
	var got scenarioGatewayGroup
	if a.protocol == ProtocolREST {
		route := Route{Method: http.MethodGet, Path: "/v2/ingress-gateway-groups/{ingress_gateway_group_id}", Args: []string{id}}
		err := a.c.REST(ctx, route, nil, &got)
		return got, err
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "ingressGatewayGroup",
		Query:     `query($id: UUID!) { ingressGatewayGroup(id: $id) { ` + gatewayGroupSelection + ` } }`,
		Variables: map[string]any{"id": id},
	}, &got)
	got.Purpose, got.Network = strings.ToLower(got.Purpose), strings.ToLower(got.Network)
	return got, err
}

func (a gatewayGroupAPI) link(ctx context.Context, holder gatewayGroupHolder, groupID string) error {
	if a.protocol == ProtocolREST {
		route := Route{Method: http.MethodPost, Path: "/v2/" + holder.kind + "-ingress-gateway-groups/link"}
		return a.c.REST(ctx, route, map[string]any{holder.kind + "_id": holder.id, "ingress_gateway_group_id": groupID}, nil)
	}
	kind := strings.ToUpper(holder.kind[:1]) + holder.kind[1:]
	field := "link" + kind + "IngressGatewayGroup"
	return a.c.GraphQL(ctx, Operation{
		Field:     field,
		Query:     `mutation($input: ` + kind + `IngressGatewayGroupPairInput!) { ` + field + `(input: $input) { ingressGatewayGroupId } }`,
		Variables: map[string]any{"input": map[string]any{holder.kind + "Id": holder.id, "ingressGatewayGroupId": groupID}},
	}, nil)
}

// ofProject returns the ids of the groups of the name in the `allowed` or the `usable` list of the
// project.
func (a gatewayGroupAPI) ofProject(ctx context.Context, list, projectID, name string) ([]string, error) {
	type page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	filter := map[string]any{"name": map[string]any{"equals": name}}
	var got page
	var err error
	if a.protocol == ProtocolREST {
		route := projectRoute(http.MethodPost, projectID, "/"+list+"-ingress-gateway-groups/search")
		err = a.c.REST(ctx, route, map[string]any{"filter": filter}, &got)
	} else {
		var project struct {
			Groups page `json:"groups"`
		}
		err = a.c.GraphQL(ctx, Operation{
			Field: "project",
			Query: `query($id: UUID!, $filter: IngressGatewayGroupFilter) { project(id: $id) { groups: ` +
				list + `IngressGatewayGroups(filter: $filter) { items { id: entityId } } } }`,
			Variables: map[string]any{"id": projectID, "filter": filter},
		}, &project)
		got = project.Groups
	}
	var ids []string
	for _, item := range got.Items {
		ids = append(ids, item.ID)
	}
	return ids, err
}
