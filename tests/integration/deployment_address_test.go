//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const (
	// servingHealthPath is the health check path a serving revision passes.
	servingHealthPath = "/"
	// The health check of a serving revision, short so that a replica is ready soon.
	servingHealthInterval   = 1
	servingHealthMaxRetries = 3
	servingHealthMaxWait    = 5

	// breakableHealthPath reads a file a replica removes when it serves breakReplicaPath.
	breakableHealthPath = "/health"
	breakReplicaPath    = "/cgi-bin/break"
)

// servingRevision is a revision whose replicas answer body on addressAppPort with the httpd of
// the default image.
type servingRevision struct {
	body string
	// healthPath is the path of the health check. The replicas are ready with
	// servingHealthPath and never with a path httpd does not have.
	healthPath string
	// perReplica makes each replica answer an id it makes at its start in place of body, and
	// answer breakReplicaPath with it after removing the file of breakableHealthPath. The host
	// names of the replicas do not tell them apart.
	perReplica bool
}

// addressedDeploymentSpec is what a deployment with an address is made of.
type addressedDeploymentSpec struct {
	// address calls the domain of the group.
	address  *Address
	groupID  string
	revision servingRevision
	replicas int
	// strategy is the default of the server when empty.
	strategy         string
	strategySettings map[string]any
}

// addressedDeployment is a ready deployment whose address answers its first revision.
type addressedDeployment struct {
	id         string
	frontendID string
	subdomain  string
	image      string
	revisionID string
}

// command serves addressAppPort.
func (r servingRevision) command() string {
	page := "echo " + r.body + " >/tmp/www/index.html"
	if r.perReplica {
		page = "cat /proc/sys/kernel/random/uuid >/tmp/www/index.html && echo ok >/tmp/www" + breakableHealthPath +
			" && printf '%s\\n' '#!/bin/sh' 'rm -f /tmp/www" + breakableHealthPath + "'" +
			" 'echo Content-Type: text/plain' 'echo' 'cat /tmp/www/index.html' >/tmp/www" + breakReplicaPath +
			" && chmod +x /tmp/www" + breakReplicaPath
	}
	return fmt.Sprintf("mkdir -p /tmp/www/cgi-bin && %s && exec httpd -f -p %d -h /tmp/www", page, addressAppPort)
}

// input is the revision as a REST create or add takes it.
func (r servingRevision) input(image string) map[string]any {
	in := deploymentRevisionInput(ProtocolREST, image, r.body)
	in["startup_command"] = r.command()
	in["ports"] = []map[string]any{{"port": addressAppPort, "protocol": "http"}}
	in["health_check"] = map[string]any{
		"port": addressAppPort, "path": r.healthPath, "interval": servingHealthInterval,
		"max_retries": servingHealthMaxRetries, "max_wait_time": servingHealthMaxWait,
	}
	return in
}

// createAddressedDeployment creates a deployment with one public address and waits until it is
// ready and its address answers 200, with the body of its revision unless perReplica. The
// cleanup terminates and purges it and waits until its ingress frontend is gone.
func createAddressedDeployment(t *testing.T, s *Scenario, spec addressedDeploymentSpec) addressedDeployment {
	t.Helper()
	ctx, setup := t.Context(), s.Call(PhaseSetup)
	project, err := setup.ProjectID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	group, err := setup.ResourceGroupID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	image, err := setup.ImageID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	name := s.Name("it-deploy-addr")
	made := addressedDeployment{subdomain: s.Name("it-dep"), image: image}
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		return removeAddressedDeployment(ctx, s.Call(PhaseCleanup), made, name)
	})
	in := map[string]any{
		"project_id": project, "resource_group_id": group, "name": name, "replica_count": spec.replicas,
		"initial_revision": spec.revision.input(image),
		"ingress_frontends": []map[string]any{
			{"target_port": addressAppPort, "ingress_gateway_group_id": spec.groupID, "subdomain": made.subdomain},
		},
	}
	if spec.strategy != "" {
		in["strategy"], in["strategy_settings"] = spec.strategy, spec.strategySettings
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := setup.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/deployments"}, in, &created); err != nil {
		t.Fatal(err)
	}
	made.id = created.ID
	made.revisionID = deploymentTarget{setup, ProtocolREST, made.id}.waitReady(t, "").currentRevision

	var page struct {
		Items []scenarioFrontend `json:"items"`
	}
	route := Route{Method: http.MethodPost, Path: "/v2/deployments/{deployment_id}/ingress-frontends/search", Args: []string{made.id}}
	if err := setup.REST(ctx, route, map[string]any{}, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("ingress frontends of the deployment = %+v, want 1", page.Items)
	}
	made.frontendID = page.Items[0].ID
	awaitMovedFrontend(t, frontendAPI{c: setup, protocol: ProtocolREST}, made.frontendID)
	awaitAddressStatus(t, spec.address, addressCall{subdomain: made.subdomain}, http.StatusOK)
	if !spec.revision.perReplica {
		awaitAddressBody(t, spec.address, made.subdomain, spec.revision.body)
	}
	return made
}

// removeAddressedDeployment terminates and purges the deployment, of the name when no id came
// back, and waits until its ingress frontend is gone.
func removeAddressedDeployment(ctx context.Context, c Caller, made addressedDeployment, name string) error {
	ids := []string{made.id}
	if made.id == "" {
		found, err := c.IDsByName(ctx, "/v2/deployments/search", name)
		if err != nil {
			return err
		}
		ids = found
	}
	var failed error
	for _, id := range ids {
		failed = errors.Join(failed, removeDeployment(ctx, c, id))
	}
	if failed != nil || made.frontendID == "" {
		return failed
	}
	route := Route{Method: http.MethodGet, Path: "/v2/ingress-frontends/{ingress_frontend_id}", Args: []string{made.frontendID}}
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		err := c.REST(ctx, route, nil, nil)
		if callErr, ok := errors.AsType[*CallError](err); ok && callErr.Status == http.StatusNotFound {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		return fmt.Errorf("the ingress frontend %s remains: %w", made.frontendID, err)
	}
	return nil
}

// answersBody reports whether the response is a 200 with the body.
func answersBody(res AddressResponse, err error, body string) bool {
	return err == nil && res.Status == http.StatusOK && strings.TrimSpace(string(res.Body)) == body
}

// awaitAddressBody requests the address until it answers the body.
func awaitAddressBody(t *testing.T, address *Address, subdomain, body string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), addressReadyTimeout)
	defer cancel()
	last := "no request"
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		res, err := address.Get(ctx, subdomain, "/", nil)
		if ctx.Err() == nil {
			last = describeAnswer(res, err)
		}
		return answersBody(res, err, body), nil
	})
	if err != nil {
		t.Fatalf("%s.%s did not answer %q, last: %s: %v", subdomain, address.Domain(), body, last, err)
	}
}

// countAnswers requests the address n times and counts the bodies. A request without a 200 fails
// the test.
func countAnswers(t *testing.T, address *Address, subdomain string, n int) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for i := range n {
		res, err := address.Get(t.Context(), subdomain, "/", nil)
		if err != nil || res.Status != http.StatusOK {
			t.Fatalf("request %d of %d: %s", i+1, n, describeAnswer(res, err))
		}
		counts[strings.TrimSpace(string(res.Body))]++
	}
	return counts
}
