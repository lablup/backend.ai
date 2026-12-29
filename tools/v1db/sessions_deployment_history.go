package main

import (
	"fmt"
	"time"
)

// The histories of a deployment and a route of v1. The values are from 26.10.3:
// models/scheduling_history/row.py, data/deployment/types.py (the categories and the statuses of a
// route) and common/data/endpoint/types.py (the lifecycle of a deployment). The tables have no
// foreign key, so their targets need no row. The migrations keep them and the worker copies them.

func deploymentTestID(n int) string { return fmt.Sprintf("33500000-0000-7000-8060-%012x", n) }
func routeTestID(n int) string      { return fmt.Sprintf("33500000-0000-7000-8061-%012x", n) }

func deploymentHistoryRows() []row {
	rows := []row{}
	day := 24 * time.Hour
	add := func(n int, table, category, phase, from, to, result string, age time.Duration) {
		v := values{
			"id": historyTestID(n), "phase": phase, "from_status": from, "to_status": to, "result": result,
			"message": fmt.Sprintf("메시지 %d", n), "attempts": 1, "created_at": ago(age), "updated_at": ago(age - time.Minute),
		}
		if table == "deployment_history" {
			v["deployment_id"], v["handler_category"] = deploymentTestID(1), category
		} else {
			v["route_id"], v["deployment_id"], v["category"] = routeTestID(1), deploymentTestID(1), category
		}
		rows = append(rows, plainRow(fmt.Sprintf("history %d", n), table, v, want{table: table, key: values{"id": historyTestID(n)},
			values: values{"from_status": from, "to_status": to, "result": result, "created_at": v["created_at"]}}))
	}
	add(21, "deployment_history", "lifecycle", "check-pending", "pending", "deploying", "SUCCESS", 3*day)
	add(22, "deployment_history", "lifecycle", "deploying", "deploying", "ready", "SUCCESS", 2*day)
	add(23, "deployment_history", "lifecycle", "destroying", "destroying", "destroyed", "SUCCESS", day)
	// Left out: another category and a success that changes nothing.
	add(24, "deployment_history", "scaling", "scaling", "ready", "ready", "SUCCESS", day)
	add(25, "deployment_history", "lifecycle", "check-ready", "ready", "ready", "SUCCESS", day)
	add(31, "route_history", "lifecycle", "provisioning", "provisioning", "running", "SUCCESS", 3*day)
	add(32, "route_history", "lifecycle", "provisioning", "provisioning", "failed_to_start", "FAILURE", 2*day)
	add(33, "route_history", "health", "health-check", "not_checked", "healthy", "SUCCESS", day)
	// Left out: a health row that changes nothing and another category.
	add(34, "route_history", "health", "health-check", "healthy", "healthy", "SUCCESS", day/2)
	add(35, "route_history", "sync", "sync", "running", "running", "SUCCESS", day/2)
	return rows
}
