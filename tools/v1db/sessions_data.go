package main

import (
	"fmt"
	"strings"
	"time"
)

// The ended sessions and kernels of v1 and their histories. The values are from 26.10.3:
// src/ai/backend/manager/models/session/row.py and kernel/row.py (columns), data/session/types.py
// and data/kernel/types.py (statuses), common/types.py (SessionTypes, SessionResult,
// ClusterMode, VFolderMount.to_json), models/scheduling_history/row.py, and
// repositories/scheduler/db_source/db_source.py (starts_at set at RUNNING, the phases enqueue and
// cancel). v1 creates a session in its user and its project (session/creators.py). 0018 changes
// them, and the worker copies the histories (internal/worker/historyimport).

func sessionTestID(n int) string { return fmt.Sprintf("33500000-0000-7000-8020-%012x", n) }
func kernelTestID(n int) string  { return fmt.Sprintf("33500000-0000-7000-8021-%012x", n) }
func historyTestID(n int) string { return fmt.Sprintf("33500000-0000-7000-8022-%012x", n) }

// testSession is one ended session. An empty field takes a successful interactive session of one
// kernel of the user s-user.
type testSession struct {
	n                    int
	name, kind, status   string
	result, cluster      string
	user                 string
	kernels              int
	environ              []string
	wantEnviron          map[string]string
	droppedEnviron       []string
	mounts               []any
	kept, dropped        []testMount
	options              values
	batchTimeout         any
	requestedStartsAt    any
	noName, noUser, null bool
	// netType and netID are the network of the session; wantNet is the network it keeps.
	netType, netID any
	wantNet        any
	hostNetwork    bool
	// group is the session group of the session.
	group any
	// grouped says that v1 stored the kernel groups of the session.
	grouped bool
}

// testMount is a mount of a kernel group, or one that 0018 leaves out.
type testMount struct{ destination, subpath, perm string }

// displayName is the name the session has after the migrations.
func (s testSession) displayName() string {
	if s.noName {
		return sessionTestID(s.n)
	}
	return s.name
}

// mountJSON is a mount as VFolderMount.to_json writes it.
func mountJSON(vfid string, m testMount) values {
	return values{
		"name": "data", "vfid": vfid, "vfsubpath": m.subpath, "host_path": "/mnt/vfroot/data",
		"kernel_path": m.destination, "mount_perm": m.perm, "usage_mode": "general",
	}
}

func testSessions() []testSession {
	long := strings.Repeat("v", 4000)
	folder := strings.ReplaceAll(mountedFolderID(), "-", "")
	// The folder is the personal one of vfOwner, in the quota scope of the user.
	scoped := "user:" + vfOwner + "/" + folder
	home := testMount{"/home/work/data", ".", "rw"}
	twice := testMount{"/home/work/data", "other", "rw"}
	missing := testMount{"/home/work/s-missing", ".", "rw"}
	deep := testMount{"/home/work/자료/" + strings.Repeat("긴", 200), "하위 폴더/" + strings.Repeat("d", 200), "ro"}
	return []testSession{
		{n: 1, name: "s-interactive",
			environ:        []string{"LANG=ko_KR.UTF-8", "EMPTY=", "UNICODE=한글 값", "LONG=" + long, "EQUALS=a=b", "my.var=1"},
			wantEnviron:    map[string]string{"LANG": "ko_KR.UTF-8", "EMPTY": "", "UNICODE": "한글 값", "LONG": long, "EQUALS": "a=b"},
			droppedEnviron: []string{"my.var"},
			mounts: []any{
				mountJSON(scoped, home), mountJSON(scoped, twice),
				mountJSON("user:"+vfOwner+"/"+strings.Repeat("f", 32), missing),
			},
			kept: []testMount{home}, dropped: []testMount{twice, missing}},
		{n: 2, name: "s-batch", kind: "batch", status: "ERROR", result: "FAILURE", batchTimeout: 3600, requestedStartsAt: ago(20 * time.Hour)},
		{n: 3, name: "s-inference", kind: "inference", status: "CANCELLED", result: "UNDEFINED", group: sessionGroupTestID(1)},
		{n: 4, name: "s-system", kind: "system", environ: []string{}, hostNetwork: true, netType: "host"},
		{n: 5, name: "s-cluster", cluster: "MULTI_NODE", kernels: 3, netType: "volatile", netID: "made-up-overlay"},
		{n: 6, name: "s-no-kernel", status: "CANCELLED", result: "UNDEFINED", kernels: -1},
		{n: 7, name: "s-of-deleted-user", user: seedGoneID},
		// Two ended sessions of one user may have one name.
		{n: 8, name: "s-batch", kind: "batch", options: values{"agent_selection_policy": "strict"}},
		{n: 9, name: "세션 " + strings.Repeat("이", 60)},
		// The NULL values of an earlier version.
		{n: 10, noName: true, null: true},
		// The row of the user was deleted, which sets user_uuid to NULL.
		{n: 11, name: "s-of-purged-user", noUser: true},
		// A vfid with no quota scope, as an earlier version wrote it.
		{n: 12, name: "s-old-mount", mounts: []any{mountJSON(folder, deep)}, kept: []testMount{deep}},
		{n: 13, name: "s-grouped", cluster: "MULTI_NODE", kernels: 3, grouped: true, options: values{"kernel_groups": []any{
			values{"role": "main", "replica_count": 1}, values{"role": "sub", "replica_count": 2},
		}}},
		{n: 14, name: "s-persistent", netType: "persistent", netID: networkTestID(1), wantNet: networkTestID(1)},
		// The network was removed: the session of v1 keeps its id.
		{n: 15, name: "s-gone-network", netType: "persistent", netID: networkTestID(9)},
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
		if s.user == "" && !s.noUser {
			s.user = seedUserID
		}
		if s.kernels == 0 {
			s.kernels = 1
		}
		if s.options == nil {
			s.options = values{}
		}
		id, group := sessionTestID(s.n), groupTestID(1)
		age := time.Duration(s.n) * time.Hour
		t := testTimes{created: ago(age + 10*time.Hour), ended: ago(age), changed: ago(age + time.Minute)}
		var user, name, started, history any
		if !s.noUser {
			user = s.user
		}
		if !s.noName {
			name = s.name
		}
		if s.status != "CANCELLED" {
			started = ago(age + 30*time.Minute)
		}
		// With no history, the session changed when it ended.
		changed := t.ended
		if !s.null {
			history, changed = values{"PENDING": t.created, s.status: t.changed}, t.changed
		}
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
			"id": id, "name": name, "session_type": strings.ToUpper(s.kind), "priority": 10, "job_priority": 3,
			"cluster_mode": s.cluster, "cluster_size": size, "options": s.options, "resource_group_id": group,
			"scaling_group_name": "s-fifo", "domain_name": seedDomain, "domain_id": seedDomainID, "group_id": seedProjectID,
			"user_uuid": user, "access_key": seedKey, "use_host_network": s.hostNetwork, "status": s.status, "result": s.result,
			"status_history": history, "created_at": t.created, "terminated_at": t.ended, "starts_at": started,
			"batch_timeout": s.batchTimeout, "requested_starts_at": s.requestedStartsAt, "session_group_id": s.group,
			"network_type": s.netType, "network_id": s.netID,
		}, want{table: "sessions", key: values{"id": id}, values: values{
			"name": s.displayName(), "session_type": s.kind, "state": state, "desired_state": "terminated", "result": result,
			"cluster_mode": strings.ReplaceAll(strings.ToLower(s.cluster), "_", "-"), "cluster_size": size,
			"tier": 10, "priority": 3, "project_id": seedProjectID, "user_id": user, "resource_group_id": group,
			"agent_selection_policy": policy, "created_at": t.created, "terminated_at": t.ended, "state_changed_at": changed,
			"started_at": started, "batch_timeout_sec": s.batchTimeout, "requested_starts_at": s.requestedStartsAt,
			"session_group_id": s.group, "network_type": s.netType, "network_id": s.wantNet,
		}})
		rows = append(rows, r)
		// The node of a deleted user is gone with its edges.
		scopes := []string{seedProjectID}
		if !s.noUser {
			scopes = append(scopes, s.user)
		}
		rows = append(rows, entityRows(r.name, "session", id, scopes...)...)
		if s.grouped {
			rows = append(rows, storedGroupRows(s, t)...)
		}
		for i := range max(s.kernels, 0) {
			kernel++
			rows = append(rows, kernelRows(testKernel{
				session: s, n: kernel, i: i, state: state, result: result, user: user, started: started, times: t,
			})...)
		}
	}
	return area{name: "sessions", rows: append(append(rows, historyRows()...), deploymentHistoryRows()...)}
}

// testTimes are the times of a session and its kernels. changed is the time of the last status.
type testTimes struct{ created, ended, changed ago }

// testKernel is the i-th kernel of a session. state and result are what it becomes.
type testKernel struct {
	session       testSession
	n, i          int
	state, result string
	user, started any
	times         testTimes
}

// kernelRows is a kernel, its allocation of cpu and, for the first one of a role, what the kernel
// group becomes.
func kernelRows(k testKernel) []row {
	s, n, i := k.session, k.n, k.i
	id, session := kernelTestID(n), sessionTestID(s.n)
	// cluster_idx counts from 1 in a role, local_rank from 0 in the session.
	role, idx, hostname := "main", 1, "main1"
	if i > 0 {
		role, idx, hostname = "sub", i, fmt.Sprintf("sub%d", i)
	}
	environ, mounts, resourceOpts := any([]string{}), any([]any{}), any(values{"shmem": "67108864"})
	var statusChanged, shmem any
	statusChanged, shmem = k.times.changed, 67108864
	changed := k.times.changed
	if s.environ != nil {
		environ = s.environ
	}
	if s.mounts != nil {
		mounts = s.mounts
	}
	if s.null {
		environ, mounts, resourceOpts, statusChanged, shmem = nil, nil, nil, nil, nil
		changed = k.times.ended
	}
	group := ref{table: "kernel_groups", column: "id", key: values{"session_id": session, "role": role}}
	r := plainRow(fmt.Sprintf("kernel %d", n), "kernels", values{
		"id": id, "session_id": session, "session_type": strings.ToUpper(s.kind), "cluster_mode": s.cluster,
		"cluster_size": max(s.kernels, 1), "cluster_role": role, "cluster_idx": idx, "local_rank": i, "cluster_hostname": hostname,
		"scaling_group": "s-fifo", "resource_group_id": groupTestID(1), "agent": "s-agent-alive", "domain_name": seedDomain,
		"group_id": seedProjectID, "user_uuid": k.user, "access_key": seedKey,
		// The image of the data has no row: it was purged.
		"image": "cr.example.com/s/python:3.13", "architecture": "x86_64", "occupied_shares": values{},
		"environ": environ, "vfolder_mounts": mounts, "resource_opts": resourceOpts,
		"repl_in_port": 2000, "repl_out_port": 2001, "stdin_port": 2002, "stdout_port": 2003, "use_host_network": false,
		"status": s.status, "result": s.result, "status_changed": statusChanged, "created_at": k.times.created,
		"terminated_at": k.times.ended, "starts_at": k.started, "status_data": values{"kernel": values{"exit_code": 1}},
	}, want{table: "kernels", key: values{"id": id}, values: values{
		"session_id": session, "state": k.state, "result": k.result, "agent_id": agentTestID(1), "is_current": true,
		"cluster_idx": idx, "local_rank": i, "cluster_hostname": hostname, "exit_code": 1, "kernel_group_id": group,
		"created_at": k.times.created, "started_at": k.started, "terminated_at": k.times.ended, "state_changed_at": changed,
	}})
	if s.grouped {
		r.values["kernel_group_id"], r.values["bootstrap_script"] = storedGroupID(s.n, role), "echo "+role
	}
	if i < 2 && !s.grouped {
		replicas := 1
		if i == 1 {
			replicas = s.kernels - 1
		}
		r.want = append(r.want, want{table: "kernel_groups", key: values{"session_id": session, "role": role}, values: values{
			"replica_count": replicas, "image_name": "cr.example.com/s/python:3.13", "architecture": "x86_64",
			"image_id": nil, "shmem": shmem,
		}})
		r.want = append(r.want, groupContentWants(s, group)...)
	}
	return []row{r, allocationRow(k, id)}
}

func groupContentWants(s testSession, group ref) []want {
	wants := []want{{table: "kernel_group_resource_slots", key: values{"kernel_group_id": group, "resource_slot_type_id": slotType("cpu")},
		values: values{"quantity": 2}}}
	for key, value := range s.wantEnviron {
		wants = append(wants, want{table: "kernel_group_environ", key: values{"kernel_group_id": group, "key": key}, values: values{"value": value}})
	}
	for _, key := range s.droppedEnviron {
		wants = append(wants, want{table: "kernel_group_environ", key: values{"kernel_group_id": group, "key": key},
			gone: "0018 leaves out a name that is not an environment variable name, with a NOTICE"})
	}
	for _, m := range s.kept {
		wants = append(wants, want{table: "kernel_group_vfolder_mounts", key: values{"kernel_group_id": group, "mount_destination": m.destination},
			values: values{"vfolder_id": mountedFolderID(), "subpath": m.subpath, "mount_perm": m.perm}})
	}
	for _, m := range s.dropped {
		wants = append(wants, want{table: "kernel_group_vfolder_mounts",
			key:  values{"kernel_group_id": group, "mount_destination": m.destination, "subpath": m.subpath},
			gone: "0018 leaves out a mount of no folder and a second mount of one destination, with a NOTICE"})
	}
	if s.null {
		wants = append(wants,
			want{table: "kernel_group_environ", key: values{"kernel_group_id": group}, gone: "environ is NULL"},
			want{table: "kernel_group_vfolder_mounts", key: values{"kernel_group_id": group}, gone: "vfolder_mounts is NULL"})
	}
	return wants
}

// allocationRow is the cpu of a kernel. v1 frees it when the kernel ends; the one of the first
// kernel was not freed. A cancelled kernel used nothing.
func allocationRow(k testKernel, kernelID string) row {
	freed := k.times.ended - ago(time.Second)
	var freeAt, used, usedAt any
	freeAt = freed
	if k.n == 1 {
		freeAt, freed = nil, k.times.ended
	}
	if k.state != "cancelled" {
		used, usedAt = 2, k.times.created
	}
	return plainRow(fmt.Sprintf("allocation %d", k.n), "resource_allocations", values{
		"kernel_id": kernelID, "slot_name": "cpu", "requested": 2, "used": used, "used_at": usedAt, "free_at": freeAt,
	}, want{table: "resource_allocations", key: values{"kernel_id": kernelID, "resource_slot_type_id": slotType("cpu")},
		values: values{"requested": 2, "used": used, "used_at": usedAt, "freed_at": freed}})
}

// historyRows is histories of the first session, its kernel and the cancelled session. The phases and
// status pairs of a session are the ones of db_source.py (enqueue, cancel) and of
// sokovan/scheduler/handlers/lifecycle with the coordinator; 26.10.3 writes no kernel history, so the
// kernel rows use the kernel statuses of the same handlers. A row older than the period of the copy is
// not read, so it is neither copied nor counted as left out.
func historyRows() []row {
	rows := []row{}
	add := func(h history) {
		var from any
		if h.from != "" {
			from = h.from
		}
		v := values{
			"id": historyTestID(h.n), "session_id": sessionTestID(h.session), "phase": h.phase, "from_status": from, "to_status": h.to,
			"result": h.result, "message": fmt.Sprintf("메시지 %d", h.n), "attempts": h.n,
			"created_at": ago(h.age), "updated_at": ago(h.age - time.Minute),
		}
		table := "session_scheduling_history"
		if h.kernel != 0 {
			table, v["kernel_id"] = "kernel_scheduling_history", kernelTestID(h.kernel)
		}
		// The migrations keep the old table.
		rows = append(rows, plainRow(fmt.Sprintf("history %d", h.n), table, v, want{table: table, key: values{"id": historyTestID(h.n)},
			values: values{
				"phase": h.phase, "from_status": from, "to_status": h.to, "result": h.result, "message": v["message"],
				"attempts": h.n, "created_at": v["created_at"], "updated_at": v["updated_at"],
			}}))
	}
	day := 24 * time.Hour
	add(history{n: 1, session: 1, phase: "enqueue", to: "PENDING", result: "SUCCESS", age: 3 * day})
	add(history{n: 2, session: 1, phase: "start-sessions", from: "PREPARED", to: "CREATING", result: "SUCCESS", age: 2 * day})
	add(history{n: 3, session: 1, phase: "terminate-sessions", from: "TERMINATING", to: "TERMINATED", result: "EXPIRED", age: day})
	// Left out: a skipped pass and a success that changes nothing.
	add(history{n: 4, session: 1, phase: "schedule-sessions", from: "PENDING", to: "PENDING", result: "SKIPPED", age: day})
	add(history{n: 5, session: 1, phase: "check-precondition", from: "SCHEDULED", to: "PREPARING", result: "SUCCESS", age: day})
	// Older than the period of the copy.
	add(history{n: 6, session: 1, phase: "enqueue", to: "PENDING", result: "SUCCESS", age: 200 * day})
	add(history{n: 7, session: 1, kernel: 1, phase: "schedule-sessions", from: "PENDING", to: "SCHEDULED", result: "SUCCESS", age: 2 * day})
	add(history{n: 8, session: 1, kernel: 1, phase: "terminate-sessions", from: "TERMINATING", to: "TERMINATED", result: "EXPIRED", age: day})
	add(history{n: 9, session: 3, phase: "cancel", from: "PENDING", to: "CANCELLED", result: "SUCCESS", age: day / 2})
	return rows
}

// history is one row of a scheduling history of v1. kernel is 0 for a session history, and an empty
// from is NULL.
type history struct {
	n, session, kernel      int
	phase, from, to, result string
	age                     time.Duration
}
