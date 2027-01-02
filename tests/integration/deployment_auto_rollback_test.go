//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

const (
	// rollbackDeployingTimeout is set once the first revision is ready, so that it bounds the
	// broken one alone. The API takes 1 second or more.
	rollbackDeployingTimeout = 90
	// missingHealthPath is a path httpd answers 404 for.
	missingHealthPath = "/missing"
	// rollbackSamplesAfter is the number of requests after the rollback.
	rollbackSamplesAfter = 20
)

// transitionRecord is what the scenario reads of a transition history record.
type transitionRecord struct {
	result    string
	errorCode string
}

func TestDeploymentAutoRollback(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.auto-rollback", protocol, func(t *testing.T, s *Scenario) {
				address := s.Address(t, AddressSetA)
				setup := s.Call(PhaseSetup)
				first := servingRevision{body: s.Name("it-rev1"), healthPath: servingHealthPath}
				broken := servingRevision{body: s.Name("it-rev2"), healthPath: missingHealthPath}
				made := createAddressedDeployment(t, s, addressedDeploymentSpec{
					address: address, groupID: ingressGatewayGroupOfDomain(t, setup, address.Domain()), revision: first, replicas: 1,
				})
				setDeployingTimeout(t, setup, made.id, rollbackDeployingTimeout)
				added := deploymentTarget{setup, ProtocolREST, made.id}.addRevisionOf(t, broken.input(made.image))

				checked := deploymentTarget{s.Call(PhaseScenario), protocol, made.id}
				checked.activate(t, added)
				awaitRolledBack(t, checked, addressedAnswer{address: address, subdomain: made.subdomain, body: first.body}, made.revisionID)

				got := countAnswers(t, address, made.subdomain, rollbackSamplesAfter)
				if got[first.body] != rollbackSamplesAfter {
					t.Errorf("answers after the rollback = %v, want %d of %q", got, rollbackSamplesAfter, first.body)
				}
				records, err := checked.rollbackRecords(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				want := transitionRecord{result: "failure", errorCode: deployment.CodeDeployingTimeout}
				if len(records) != 1 || records[0] != want {
					t.Errorf("records of the move to rolling_back = %+v, want one %+v", records, want)
				}
			})
		})
	}
}

// setDeployingTimeout changes the deploying timeout of the deployment, which a create does not
// take, and checks the value of the response.
func setDeployingTimeout(t *testing.T, c Caller, id string, seconds int) {
	t.Helper()
	var got struct {
		DeployingTimeoutSeconds int `json:"deploying_timeout_seconds"`
	}
	route := Route{Method: http.MethodPatch, Path: "/v2/deployments/{deployment_id}", Args: []string{id}}
	if err := c.REST(t.Context(), route, map[string]any{"deploying_timeout_seconds": seconds}, &got); err != nil {
		t.Fatal(err)
	}
	if got.DeployingTimeoutSeconds != seconds {
		t.Fatalf("deploying timeout = %d, want %d", got.DeployingTimeoutSeconds, seconds)
	}
}

// addressedAnswer is what an address has to answer.
type addressedAnswer struct {
	address   *Address
	subdomain string
	body      string
}

// awaitRolledBack reads the deployment until it is ready with the revision as both its current
// and its target one, which the rollback sets. Each round the address has to answer.
func awaitRolledBack(t *testing.T, d deploymentTarget, answer addressedAnswer, revision string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), deploymentReadyTimeout)
	defer cancel()
	var last deploymentView
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		res, err := answer.address.Get(ctx, answer.subdomain, "/", nil)
		// A request cut off by the end of the wait is not a failed answer.
		if ctx.Err() != nil {
			return false, nil
		}
		if !answersBody(res, err, answer.body) {
			return false, fmt.Errorf("the address did not answer %q: %s", answer.body, describeAnswer(res, err))
		}
		got, err := d.read(ctx)
		if err != nil {
			return false, err
		}
		last = got
		return got.state == "ready" && got.targetRevisionID == revision && got.currentRevision == revision, nil
	})
	if err != nil {
		t.Fatalf("deployment %s did not roll back to %q: state %q, current %q, target %q: %v",
			d.id, revision, last.state, last.currentRevision, last.targetRevisionID, err)
	}
}

// rollbackRecords returns the history records of the moves of the deployment from deploying to
// rolling_back. The steps inside rolling_back record that state on both sides.
func (d deploymentTarget) rollbackRecords(ctx context.Context) ([]transitionRecord, error) {
	var out []transitionRecord
	add := func(result, code string) {
		out = append(out, transitionRecord{result: strings.ToLower(result), errorCode: code})
	}
	fromState := map[string]any{"equals": string(deployment.StateDeploying)}
	toState := map[string]any{"equals": string(deployment.StateRollingBack)}
	target := map[string]any{"type": "deployment", "id": d.id}
	if d.protocol == ProtocolGraphQL {
		var got struct {
			Items []struct {
				Result    string `json:"result"`
				ErrorCode string `json:"errorCode"`
			} `json:"items"`
		}
		err := d.c.GraphQL(ctx, Operation{
			Field: "scopedTransitionHistories",
			Query: `query($target: TransitionHistoryTargetInput!, $filter: ScopedTransitionHistoryFilter) ` +
				`{ scopedTransitionHistories(target: $target, filter: $filter) { items { result errorCode } } }`,
			Variables: map[string]any{"target": target, "filter": map[string]any{"fromState": fromState, "toState": toState}},
		}, &got)
		for _, item := range got.Items {
			add(item.Result, item.ErrorCode)
		}
		return out, err
	}
	var got struct {
		Items []struct {
			Result    string `json:"result"`
			ErrorCode string `json:"error_code"`
		} `json:"items"`
	}
	in := map[string]any{"target": target, "filter": map[string]any{"from_state": fromState, "to_state": toState}}
	err := d.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/transition-history/scoped/search"}, in, &got)
	for _, item := range got.Items {
		add(item.Result, item.ErrorCode)
	}
	return out, err
}
