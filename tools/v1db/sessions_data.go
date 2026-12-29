package main

import (
	"fmt"
	"strings"
	"time"
)

// The ended sessions and kernels of v1 and their histories. The values are from 26.10.3:
// src/ai/backend/manager/models/session/row.py and kernel/row.py (columns), data/session/types.py
// and data/kernel/types.py (statuses), common/types.py (SessionTypes, SessionResult,
// ClusterMode), models/scheduling_history/row.py. v1 creates a session in its user and its
// project (session/creators.py). 0018 changes them, and the worker copies the histories
// (internal/worker/historyimport).

func sessionTestID(n int) string { return fmt.Sprintf("33500000-0000-7000-8020-%012x", n) }
func kernelTestID(n int) string  { return fmt.Sprintf("33500000-0000-7000-8021-%012x", n) }
func historyTestID(n int) string { return fmt.Sprintf("33500000-0000-7000-8022-%012x", n) }

// testSession is one ended session. An empty field takes a successful interactive session of one
// kernel of the user s-user.
type testSession struct {
	n                  int
	name, kind, status string
	result, cluster    string
	user               string
	kernels            int
	environ            []string
	wantEnviron        map[string]string
	mount              bool
	options            values
}

func testSessions() []testSession {
	long := strings.Repeat("v", 4000)
	return []testSession{
		{n: 1, name: "s-interactive", environ: []string{"LANG=ko_KR.UTF-8", "EMPTY=", "UNICODE=한글 값", "LONG=" + long, "EQUALS=a=b"},
			wantEnviron: map[string]string{"LANG": "ko_KR.UTF-8", "EMPTY": "", "UNICODE": "한글 값", "LONG": long, "EQUALS": "a=b"}, mount: true},
		{n: 2, name: "s-batch", kind: "batch", status: "ERROR", result: "FAILURE"},
		{n: 3, name: "s-inference", kind: "inference", status: "CANCELLED", result: "UNDEFINED"},
		{n: 4, name: "s-system", kind: "system", environ: []string{}},
		{n: 5, name: "s-cluster", cluster: "MULTI_NODE", kernels: 3},
		{n: 6, name: "s-no-kernel", status: "CANCELLED", result: "UNDEFINED", kernels: -1},
		{n: 7, name: "s-of-deleted-user", user: seedGoneID},
		// Two ended sessions of one user may have one name.
		{n: 8, name: "s-batch", kind: "batch", options: values{"agent_selection_policy": "strict"}},
		{n: 9, name: "세션 " + strings.Repeat("이", 60)},
	}
}

func sessionArea() area {
	rows := []row{}
	kernel := 0
	for _, s := range testSessions() {
		if s.kind == "" {
			s.kind = "interactive"
		}
		if s.status == "" {
			s.status = "TERMINATED"
		}
		if s.result == "" {
			s.result = "SUCCESS"
		}
		if s.cluster == "" {
			s.cluster = "SINGLE_NODE"
		}
		if s.user == "" {
			s.user = seedUserID
		}
		if s.kernels == 0 {
			s.kernels = 1
		}
		if s.options == nil {
			s.options = values{}
		}
		id, group := sessionTestID(s.n), groupTestID(1)
		created, ended := ago(time.Duration(s.n+10)*time.Hour), ago(time.Duration(s.n)*time.Hour)
		state, result := "terminated", strings.ToLower(s.result)
		if s.status == "CANCELLED" {
			state = "cancelled"
		}
		if s.status == "ERROR" {
			result = "failure"
		}
		policy := "preferred"
		if p, ok := s.options["agent_selection_policy"].(string); ok {
			policy = p
		}
		size := max(s.kernels, 1)
		r := plainRow(fmt.Sprintf("session %d", s.n), "sessions", values{
			"id": id, "name": s.name, "session_type": strings.ToUpper(s.kind), "priority": 10, "job_priority": 3,
			"cluster_mode": s.cluster, "cluster_size": size, "options": s.options, "resource_group_id": group,
			"scaling_group_name": "s-fifo", "domain_name": seedDomain, "domain_id": seedDomainID, "group_id": seedProjectID,
			"user_uuid": s.user, "access_key": seedKey, "use_host_network": false, "status": s.status, "result": s.result,
			"status_history": values{"PENDING": created, s.status: ended}, "created_at": created, "terminated_at": ended,
		}, want{table: "sessions", key: values{"id": id}, values: values{
			"name": s.name, "session_type": s.kind, "state": state, "desired_state": "terminated", "result": result,
			"cluster_mode": strings.ReplaceAll(strings.ToLower(s.cluster), "_", "-"), "cluster_size": size,
			"tier": 10, "priority": 3, "project_id": seedProjectID, "user_id": s.user, "resource_group_id": group,
			"agent_selection_policy": policy, "created_at": created, "terminated_at": ended, "state_changed_at": ended,
		}})
		rows = append(rows, r)
		rows = append(rows, entityRows(r.name, "session", id, s.user, seedProjectID)...)
		for i := range max(s.kernels, 0) {
			kernel++
			rows = append(rows, kernelRows(testKernel{
				session: s, n: kernel, i: i, state: state, result: result, created: created, ended: ended,
			})...)
		}
	}
	return area{name: "sessions", rows: append(rows, historyRows()...)}
}

// testKernel is the i-th kernel of a session. state and result are what it becomes.
type testKernel struct {
	session        testSession
	n, i           int
	state, result  string
	created, ended ago
}

// kernelRows is a kernel, its allocation of cpu and, for the first one of a role, what the kernel
// group becomes.
func kernelRows(t testKernel) []row {
	s, n, i, state, result, created, ended := t.session, t.n, t.i, t.state, t.result, t.created, t.ended
	id, session := kernelTestID(n), sessionTestID(s.n)
	role, hostname := "main", "main1"
	if i > 0 {
		role, hostname = "sub", fmt.Sprintf("sub%d", i)
	}
	environ := s.environ
	if environ == nil {
		environ = []string{}
	}
	mounts := []any{}
	if s.mount {
		mounts = []any{values{
			"name": "s-folder", "vfid": "project:" + seedProjectID + "/" + strings.ReplaceAll(seedFolderID, "-", ""),
			"vfsubpath": ".", "kernel_path": "/home/work/s-folder", "mount_perm": "rw",
		}}
	}
	group := ref{table: "kernel_groups", column: "id", key: values{"session_id": session, "role": role}}
	k := plainRow(fmt.Sprintf("kernel %d", n), "kernels", values{
		"id": id, "session_id": session, "session_type": strings.ToUpper(s.kind), "cluster_mode": s.cluster,
		"cluster_size": max(s.kernels, 1), "cluster_role": role, "cluster_idx": i + 1, "local_rank": i, "cluster_hostname": hostname,
		"scaling_group": "s-fifo", "resource_group_id": groupTestID(1), "agent": "s-agent-alive", "domain_name": seedDomain,
		"group_id": seedProjectID, "user_uuid": s.user, "access_key": seedKey,
		// The image of the data has no row: it was purged.
		"image": "cr.example.com/s/python:3.13", "architecture": "x86_64", "occupied_shares": values{},
		"environ": environ, "vfolder_mounts": mounts, "resource_opts": values{"shmem": "67108864"},
		"repl_in_port": 2000, "repl_out_port": 2001, "stdin_port": 2002, "stdout_port": 2003, "use_host_network": false,
		"status": s.status, "result": s.result, "status_changed": ended, "created_at": created, "terminated_at": ended,
		"status_data": values{"kernel": values{"exit_code": 1}},
	}, want{table: "kernels", key: values{"id": id}, values: values{
		"session_id": session, "state": state, "result": result, "agent_id": agentTestID(1), "is_current": true,
		"cluster_idx": i + 1, "exit_code": 1, "kernel_group_id": group, "terminated_at": ended, "state_changed_at": ended,
	}})
	if i < 2 {
		replicas := 1
		if i == 1 {
			replicas = s.kernels - 1
		}
		k.want = append(k.want, want{table: "kernel_groups", key: values{"session_id": session, "role": role}, values: values{
			"replica_count": replicas, "image_name": "cr.example.com/s/python:3.13", "architecture": "x86_64",
			"image_id": nil, "shmem": 67108864,
		}})
		for key, value := range s.wantEnviron {
			k.want = append(k.want, want{table: "kernel_group_environ", key: values{"kernel_group_id": group, "key": key}, values: values{"value": value}})
		}
		if s.mount {
			k.want = append(k.want, want{table: "kernel_group_vfolder_mounts", key: values{"kernel_group_id": group, "vfolder_id": seedFolderID},
				values: values{"subpath": ".", "mount_destination": "/home/work/s-folder", "mount_perm": "rw"}})
		}
		k.want = append(k.want, want{table: "kernel_group_resource_slots", key: values{"kernel_group_id": group, "resource_slot_type_id": slotType("cpu")},
			values: values{"quantity": 2}})
	}
	// An allocation of an ended kernel that v1 did not free.
	a := plainRow(fmt.Sprintf("allocation %d", n), "resource_allocations", values{
		"kernel_id": id, "slot_name": "cpu", "requested": 2, "used": 2, "used_at": created,
	}, want{table: "resource_allocations", key: values{"kernel_id": id, "resource_slot_type_id": slotType("cpu")}, values: values{"requested": 2, "used": 2, "freed_at": ended}})
	return []row{k, a}
}

// historyRows is the histories of the first session and its kernel. A row older than the period of
// the copy is not read, so it is neither copied nor counted as left out.
func historyRows() []row {
	rows := []row{}
	session, kernel := sessionTestID(1), kernelTestID(1)
	add := func(n int, table, from, to, result string, age time.Duration) {
		v := values{
			"id": historyTestID(n), "session_id": session, "phase": "schedule", "from_status": from, "to_status": to,
			"result": result, "message": "메시지", "attempts": 1, "created_at": ago(age), "updated_at": ago(age),
		}
		if table == "kernel_scheduling_history" {
			v["kernel_id"] = kernel
		}
		// The migrations keep the old table.
		rows = append(rows, plainRow(fmt.Sprintf("history %d", n), table, v, want{table: table, key: values{"id": historyTestID(n)}, values: values{"from_status": from, "to_status": to, "result": result}}))
	}
	day := 24 * time.Hour
	add(1, "session_scheduling_history", "PENDING", "SCHEDULED", "SUCCESS", 3*day)
	add(2, "session_scheduling_history", "PREPARED", "RUNNING", "SUCCESS", 2*day)
	add(3, "session_scheduling_history", "RUNNING", "TERMINATED", "FAILURE", day)
	// Left out: a skipped pass and a success that changes nothing.
	add(4, "session_scheduling_history", "PENDING", "PENDING", "SKIPPED", day)
	add(5, "session_scheduling_history", "RUNNING", "RUNNING", "SUCCESS", day)
	// Older than the period of the copy.
	add(6, "session_scheduling_history", "PENDING", "SCHEDULED", "SUCCESS", 200*day)
	add(7, "kernel_scheduling_history", "PENDING", "SCHEDULED", "SUCCESS", 2*day)
	add(8, "kernel_scheduling_history", "RUNNING", "TERMINATED", "SUCCESS", day)
	return rows
}
