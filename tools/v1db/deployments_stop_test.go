package main

import "testing"

// TestDeploymentMigrateStops changes one value of the data to one the migration of the deployments
// stops on, and checks that the run names it.
func TestDeploymentMigrateStops(t *testing.T) {
	t.Parallel()
	ready := dpID(dpDeploymentKind, dpReady)
	group := dpID(dpGroupKind, dpReady)
	revision := dpID(dpRevisionKind, dpReady*10+1)
	route := dpID(dpRouteKind, 2)
	rule := dpID(dpRuleKind, 1)
	deployment := func(set string) string { return "UPDATE public.endpoints SET " + set + " WHERE id = '" + ready + "'" }
	replicas := func(set string) string {
		return "UPDATE public.replica_groups SET " + set + " WHERE id = '" + group + "'"
	}
	revisions := func(set string) string {
		return "UPDATE public.deployment_revisions SET " + set + " WHERE id = '" + revision + "'"
	}
	routes := func(set string) string { return "UPDATE public.routings SET " + set + " WHERE id = '" + route + "'" }
	rules := func(set string) string {
		return "UPDATE public.endpoint_auto_scaling_rules SET " + set + " WHERE id = '" + rule + "'"
	}
	// The replica tables have their v2 names when 0051 runs.
	stop := func(sql, id string) stopCase { return stopCase{version: 51, sql: []string{sql}, want: []string{id}} }
	checkStops(t, map[string]stopCase{
		"unknown lifecycle stage":     stop(deployment("lifecycle_stage = 'made-up'"), ready),
		"owner that is not a user":    stop(deployment("session_owner = '"+dpPurgedOwner+"'"), ready),
		"negative replicas":           stop(deployment("replicas = -1"), ready),
		"unknown selection policy":    stop(deployment(`options = '{"agent_selection_policy": "any"}'`), ready),
		"timeout under 1":             stop(deployment(`options = '{"handler_options": {"default": {"timeout": 0}}}'`), ready),
		"strategy spec not an object": stop("UPDATE public.deployment_policies SET strategy_spec = '[]' WHERE endpoint = '"+ready+"'", ready),
		"unknown group lifecycle":     stop(replicas("lifecycle = 'made-up'"), group),
		"traffic weight over 100":     stop(replicas("traffic_weight = 101"), group),
		"shared session group":        stop(replicas("session_group_id = '"+dpID(dpSessionGroupKind, dpBlueGreenDeploying)+"'"), group),
		"group of two deployments":    stop(deployment("primary_replica_group_id = '"+dpID(dpGroupKind, dpBlueGreenDeploying)+"'"), dpID(dpGroupKind, dpBlueGreenDeploying)),
		"unknown cluster mode":        stop(revisions("cluster_mode = 'made-up'"), revision),
		"unknown mount permission":    stop(revisions("model_mount_perm = 'made-up'"), revision),
		"extra mounts not a list":     stop(revisions("extra_mounts = '{}'"), revision),
		"preset values not a list":    stop(revisions("preset_values = '{}'"), revision),
		"unknown route status":        stop(routes("status = 'made-up'"), route),
		"unfinished route, no group":  stop("UPDATE public.endpoints SET primary_replica_group_id = NULL WHERE id = '"+ready+"'", route),
		"threshold that is no number": stop(rules("min_threshold = 'high'"), rule),
		"rule with no threshold":      stop(rules("min_threshold = NULL, max_threshold = NULL"), rule),
		"step size under 1":           stop(rules("step_size = 0"), rule),
		"model deployment with no node": {
			version: 111,
			after:   110,
			sql:     []string{"DELETE FROM public.virtual_entities WHERE entity_type = 'deployment' AND entity_id = '" + ready + "'"},
			want:    []string{ready},
		},
	})
}
