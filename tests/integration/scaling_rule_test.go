//go:build integration

// The auto scaling rule scenarios. Whether a rule changes the replica count is not checked: the
// thresholds are ones the metric of the preset, which is 0, never passes.

package integration

import (
	"context"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"testing"
)

// scalingRuleValues are the values of a rule the scenarios set and read back.
type scalingRuleValues struct {
	MetricPresetID  string
	StepSize        int
	CooldownSeconds int
	MinThreshold    string
	MaxThreshold    string
	MinReplicas     int
	// MinReplicasNull tells a null or left out minimum from 0.
	MinReplicasNull bool
	MaxReplicas     int
}

type scalingRule struct {
	ID     string
	Values scalingRuleValues
}

type scalingRuleREST struct {
	ID              string `json:"id"`
	MetricPresetID  string `json:"metric_preset_id"`
	StepSize        int    `json:"step_size"`
	CooldownSeconds int    `json:"cooldown_seconds"`
	MinThreshold    string `json:"min_threshold"`
	MaxThreshold    string `json:"max_threshold"`
	MinReplicas     *int   `json:"min_replicas"`
	MaxReplicas     int    `json:"max_replicas"`
}

type scalingRuleGraphQL struct {
	ID              string `json:"fieldId"`
	MetricPresetID  string `json:"metricPresetId"`
	StepSize        int    `json:"stepSize"`
	CooldownSeconds int    `json:"cooldownSeconds"`
	MinThreshold    string `json:"minThreshold"`
	MaxThreshold    string `json:"maxThreshold"`
	MinReplicas     *int   `json:"minReplicas"`
	MaxReplicas     int    `json:"maxReplicas"`
}

// scalingRuleOf is a rule to create: the deployment it is of and its values.
type scalingRuleOf struct {
	DeploymentID string
	Values       scalingRuleValues
}

// scalingRuleTarget is what a rule needs: a deployment of one replica and a metric preset.
type scalingRuleTarget struct {
	DeploymentID   string
	MetricPresetID string
}

func TestDeploymentCreateScalingRule(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.create-scaling-rule", protocol, func(t *testing.T, s *Scenario) {
				target := newScalingRuleTarget(t, s)
				want := newScalingRuleValues(target.MetricPresetID)
				c := s.Call(PhaseScenario)
				id := createScalingRule(t, c, protocol, scalingRuleOf{DeploymentID: target.DeploymentID, Values: want})
				checkScalingRules(t, readScalingRules(t, c, protocol, target.DeploymentID), []scalingRule{{ID: id, Values: want}})
			})
		})
	}
}

func TestDeploymentEditScalingRule(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.edit-scaling-rule", protocol, func(t *testing.T, s *Scenario) {
				target := newScalingRuleTarget(t, s)
				id := createScalingRule(t, s.Call(PhaseSetup), ProtocolREST, scalingRuleOf{DeploymentID: target.DeploymentID, Values: newScalingRuleValues(target.MetricPresetID)})
				want := scalingRuleValues{
					MetricPresetID: target.MetricPresetID, StepSize: 3, CooldownSeconds: 900,
					MinThreshold: "-2000", MaxThreshold: "2000000000", MinReplicas: 0, MaxReplicas: 6,
				}
				c := s.Call(PhaseScenario)
				editScalingRule(t, c, protocol, scalingRule{ID: id, Values: want})
				checkScalingRules(t, readScalingRules(t, c, protocol, target.DeploymentID), []scalingRule{{ID: id, Values: want}})
			})
		})
	}
}

func TestDeploymentDeleteScalingRule(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.delete-scaling-rule", protocol, func(t *testing.T, s *Scenario) {
				target := newScalingRuleTarget(t, s)
				want := newScalingRuleValues(target.MetricPresetID)
				id := createScalingRule(t, s.Call(PhaseSetup), ProtocolREST, scalingRuleOf{DeploymentID: target.DeploymentID, Values: want})
				c := s.Call(PhaseScenario)
				checkScalingRules(t, readScalingRules(t, c, protocol, target.DeploymentID), []scalingRule{{ID: id, Values: want}})
				deleteScalingRule(t, c, protocol, id)
				checkScalingRules(t, readScalingRules(t, c, protocol, target.DeploymentID), nil)
			})
		})
	}
}

// newScalingRuleTarget creates the deployment and the metric preset of a rule. The cleanups run in
// reverse order: the rules of the deployment, the deployment, then the metric preset.
func newScalingRuleTarget(t *testing.T, s *Scenario) scalingRuleTarget {
	t.Helper()
	target := scalingRuleTarget{MetricPresetID: createScalingRuleMetricPreset(t, s)}
	target.DeploymentID = createDeployment(t, s)
	Cleanup(t, func(ctx context.Context) error {
		return removeScalingRules(ctx, s.Call(PhaseCleanup), target.DeploymentID)
	})
	return target
}

func createScalingRuleMetricPreset(t *testing.T, s *Scenario) string {
	t.Helper()
	name := s.Name("it-scaling-rule")
	at := func(id string) Route {
		return Route{Method: http.MethodPost, Path: "/v2/metric-presets/{metric_preset_id}/purge", Args: []string{id}}
	}
	var created struct {
		ID string `json:"id"`
	}
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		c := s.Call(PhaseCleanup)
		if created.ID != "" {
			return c.REST(ctx, at(created.ID), nil, nil)
		}
		ids, err := c.IDsByName(ctx, "/v2/metric-presets/search", name)
		for _, id := range ids {
			err = errors.Join(err, c.REST(ctx, at(id), nil, nil))
		}
		return err
	})
	in := map[string]any{
		"name": name, "metric_name": name, "query_template": "vector(0)", "target_type": "session",
		"filter_labels": []string{}, "group_labels": []string{},
	}
	route := Route{Method: http.MethodPost, Path: "/v2/metric-presets"}
	if err := s.Call(PhaseSetup).REST(t.Context(), route, in, &created); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func newScalingRuleValues(metricPresetID string) scalingRuleValues {
	return scalingRuleValues{
		MetricPresetID: metricPresetID, StepSize: 2, CooldownSeconds: 600,
		MinThreshold: "-1000", MaxThreshold: "1000000000", MinReplicas: 1, MaxReplicas: 4,
	}
}

// scalingRuleDecimal writes a decimal in one form: the server may write it in another.
func scalingRuleDecimal(text string) string {
	value, ok := new(big.Rat).SetString(text)
	if !ok {
		return text
	}
	return value.RatString()
}

func (r scalingRuleREST) rule() scalingRule {
	var minReplicas int
	if r.MinReplicas != nil {
		minReplicas = *r.MinReplicas
	}
	return scalingRule{ID: r.ID, Values: scalingRuleValues{
		MetricPresetID: r.MetricPresetID, StepSize: r.StepSize, CooldownSeconds: r.CooldownSeconds,
		MinThreshold: scalingRuleDecimal(r.MinThreshold), MaxThreshold: scalingRuleDecimal(r.MaxThreshold),
		MinReplicas: minReplicas, MinReplicasNull: r.MinReplicas == nil, MaxReplicas: r.MaxReplicas,
	}}
}

func (r scalingRuleGraphQL) rule() scalingRule {
	return scalingRuleREST(r).rule()
}

func (v scalingRuleValues) restInput() map[string]any {
	return map[string]any{
		"metric_preset_id": v.MetricPresetID, "step_size": v.StepSize, "cooldown_seconds": v.CooldownSeconds,
		"min_threshold": v.MinThreshold, "max_threshold": v.MaxThreshold,
		"min_replicas": v.MinReplicas, "max_replicas": v.MaxReplicas,
	}
}

func (v scalingRuleValues) graphQLInput() map[string]any {
	return map[string]any{
		"metricPresetId": v.MetricPresetID, "stepSize": v.StepSize, "cooldownSeconds": v.CooldownSeconds,
		"minThreshold": v.MinThreshold, "maxThreshold": v.MaxThreshold,
		"minReplicas": v.MinReplicas, "maxReplicas": v.MaxReplicas,
	}
}

func scalingRuleRoute(method, suffix, id string) Route {
	return Route{Method: method, Path: "/v2/deployment-auto-scaling-rules/{deployment_auto_scaling_rule_id}" + suffix, Args: []string{id}}
}

func createScalingRule(t *testing.T, c Caller, protocol Protocol, of scalingRuleOf) string {
	t.Helper()
	if protocol == ProtocolGraphQL {
		create := Operation{
			Field:     "createDeploymentAutoScalingRule",
			Query:     `mutation($id: UUID!, $input: CreateDeploymentAutoScalingRuleInput!) { createDeploymentAutoScalingRule(deploymentId: $id, input: $input) { fieldId } }`,
			Variables: map[string]any{"id": of.DeploymentID, "input": of.Values.graphQLInput()},
		}
		var created scalingRuleGraphQL
		if err := c.GraphQL(t.Context(), create, &created); err != nil {
			t.Fatal(err)
		}
		return created.ID
	}
	route := Route{Method: http.MethodPost, Path: "/v2/deployments/{deployment_id}/auto-scaling-rules", Args: []string{of.DeploymentID}}
	var created scalingRuleREST
	if err := c.REST(t.Context(), route, of.Values.restInput(), &created); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func editScalingRule(t *testing.T, c Caller, protocol Protocol, to scalingRule) {
	t.Helper()
	var err error
	if protocol == ProtocolGraphQL {
		err = c.GraphQL(t.Context(), Operation{
			Field:     "updateDeploymentAutoScalingRule",
			Query:     `mutation($id: UUID!, $input: UpdateDeploymentAutoScalingRuleInput!) { updateDeploymentAutoScalingRule(id: $id, input: $input) { fieldId } }`,
			Variables: map[string]any{"id": to.ID, "input": to.Values.graphQLInput()},
		}, nil)
	} else {
		err = c.REST(t.Context(), scalingRuleRoute(http.MethodPatch, "", to.ID), to.Values.restInput(), nil)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func deleteScalingRule(t *testing.T, c Caller, protocol Protocol, id string) {
	t.Helper()
	var err error
	if protocol == ProtocolGraphQL {
		err = c.GraphQL(t.Context(), Operation{
			Field:     "purgeDeploymentAutoScalingRule",
			Query:     `mutation($id: UUID!) { purgeDeploymentAutoScalingRule(id: $id) { fieldId } }`,
			Variables: map[string]any{"id": id},
		}, nil)
	} else {
		err = c.REST(t.Context(), scalingRuleRoute(http.MethodPost, "/purge", id), nil, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// readScalingRules returns the rules of the deployment.
func readScalingRules(t *testing.T, c Caller, protocol Protocol, deploymentID string) []scalingRule {
	t.Helper()
	var rules []scalingRule
	if protocol == ProtocolGraphQL {
		read := Operation{
			Field: "deployment",
			Query: `query($id: UUID!) { deployment(id: $id) { autoScalingRules { items {
				fieldId metricPresetId stepSize cooldownSeconds minThreshold maxThreshold minReplicas maxReplicas } } } }`,
			Variables: map[string]any{"id": deploymentID},
		}
		var got struct {
			AutoScalingRules struct {
				Items []scalingRuleGraphQL `json:"items"`
			} `json:"autoScalingRules"`
		}
		if err := c.GraphQL(t.Context(), read, &got); err != nil {
			t.Fatal(err)
		}
		for _, item := range got.AutoScalingRules.Items {
			rules = append(rules, item.rule())
		}
		return rules
	}
	items, err := searchScalingRules(t.Context(), c, deploymentID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		rules = append(rules, item.rule())
	}
	return rules
}

func searchScalingRules(ctx context.Context, c Caller, deploymentID string) ([]scalingRuleREST, error) {
	route := Route{Method: http.MethodPost, Path: "/v2/deployments/{deployment_id}/auto-scaling-rules/search", Args: []string{deploymentID}}
	var page struct {
		Items []scalingRuleREST `json:"items"`
	}
	err := c.REST(ctx, route, map[string]any{}, &page)
	return page.Items, err
}

// checkScalingRules compares the rules read back with those wanted, whose decimals may be written
// in any form.
func checkScalingRules(t *testing.T, got, want []scalingRule) {
	t.Helper()
	wanted := slices.Clone(want)
	for i, r := range wanted {
		wanted[i].Values.MinThreshold = scalingRuleDecimal(r.Values.MinThreshold)
		wanted[i].Values.MaxThreshold = scalingRuleDecimal(r.Values.MaxThreshold)
	}
	if !slices.Equal(got, wanted) {
		t.Fatalf("auto scaling rules = %+v, want %+v", got, wanted)
	}
}

// removeScalingRules deletes the rules of the deployment, which is the scenario's own.
func removeScalingRules(ctx context.Context, c Caller, deploymentID string) error {
	if deploymentID == "" {
		return nil
	}
	rules, err := searchScalingRules(ctx, c, deploymentID)
	for _, r := range rules {
		err = errors.Join(err, c.REST(ctx, scalingRuleRoute(http.MethodPost, "/purge", r.ID), nil, nil))
	}
	return err
}
