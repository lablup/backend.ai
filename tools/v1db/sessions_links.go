package main

import (
	"fmt"
	"time"
)

// The networks, the session groups, the dependencies and the kernel groups that v1 stored. The
// values are from 26.10.3: models/network/{row,creators}.py (created in its project),
// models/session_group/{row,creators}.py (created in its project and its owner),
// data/session_group/types.py (placement), models/session/creators.py (dependencies) and
// repositories/scheduler/db_source/db_source.py (enqueue writes the kernel groups). 0017 and 0018
// change them.

func networkTestID(n int) string      { return fmt.Sprintf("33500000-0000-7000-8030-%012x", n) }
func sessionGroupTestID(n int) string { return fmt.Sprintf("33500000-0000-7000-8031-%012x", n) }

// storedGroupID is the kernel group of the role of the n-th session.
func storedGroupID(n int, role string) string {
	kind := 0x8032
	if role == "sub" {
		kind = 0x8033
	}
	return fmt.Sprintf("33500000-0000-7000-%04x-%012x", kind, n)
}

// sessionLinkArea is the rows a session refers to.
func sessionLinkArea() area {
	rows := []row{}
	const made = ago(300 * time.Hour)
	for i, name := range []string{"s-network", "네트워크"} {
		id, ref := networkTestID(i+1), fmt.Sprintf("made-up-net-%d", i+1)
		options := values{}
		if i == 0 {
			options = values{"subnet": "10.1.0.0/24", "mtu": 1450}
		}
		r := plainRow(name, "networks", values{
			"id": id, "name": name, "ref_name": ref, "driver": "overlay", "options": options,
			"project": seedProjectID, "domain_name": seedDomain, "created_at": made, "updated_at": made,
		}, want{table: "networks", key: values{"id": id}, values: values{
			"name": name, "driver": "overlay", "project_id": seedProjectID, "state": "ready", "desired_state": nil,
			"state_changed_at": made, "created_at": made,
		}})
		r.want = append(r.want, want{table: "runtime_objects", key: values{"target_type": "network", "target_id": id}, values: values{
			"external_kind": "network", "external_id": ref, "observed": options, "observed_state": nil, "observed_at": nil,
		}})
		rows = append(rows, r)
		rows = append(rows, entityRows(name, "network", id, seedProjectID)...)
	}
	for i, g := range []struct {
		direction, enforcement string
		deleted                any
	}{
		{"spread", "preferred", nil}, {"pack", "strict", ago(100 * time.Hour)}, {"none", "preferred", nil},
	} {
		id, name := sessionGroupTestID(i+1), fmt.Sprintf("session group %d", i+1)
		rows = append(rows, plainRow(name, "session_groups", values{
			"id": id, "domain_id": seedDomainID, "project_id": seedProjectID, "owner_user_id": seedUserID,
			"placement_direction": g.direction, "placement_enforcement": g.enforcement, "deleted_at": g.deleted, "created_at": made,
		}, want{table: "session_groups", key: values{"id": id}, values: values{
			"project_id": seedProjectID, "owner_user_id": seedUserID, "placement_direction": g.direction,
			"placement_enforcement": g.enforcement, "deleted_at": g.deleted, "created_at": made, "updated_at": made,
		}}))
		rows = append(rows, entityRows(name, "session_group", id, seedProjectID, seedUserID)...)
	}
	return area{name: "session_links", rows: rows}
}

func sessionDependencyArea() area {
	rows := []row{}
	for _, d := range [][2]int{{2, 1}, {3, 1}, {3, 2}} {
		v := values{"session_id": sessionTestID(d[0]), "depends_on": sessionTestID(d[1])}
		rows = append(rows, plainRow(fmt.Sprintf("dependency %d on %d", d[0], d[1]), "session_dependencies", v,
			want{table: "session_dependencies", key: v}))
	}
	return area{name: "session_dependencies", rows: rows}
}

// storedGroupRows are the kernel groups v1 wrote for a session, which 0018 keeps as they are and
// gives the image, the architecture and the bootstrap script of their first kernel. The settings
// differ from the ones of the kernels, so a group made again from a kernel does not match.
func storedGroupRows(s testSession, t testTimes) []row {
	rows := []row{}
	for _, g := range []struct {
		role     string
		replicas int
	}{{"main", 1}, {"sub", s.kernels - 1}} {
		id := storedGroupID(s.n, g.role)
		label := fmt.Sprintf("kernel group %d %s", s.n, g.role)
		session := sessionTestID(s.n)
		rows = append(rows,
			plainRow(label, "kernel_groups", values{
				"id": id, "session_id": session, "role": g.role, "shmem": 134217728, "startup_command": "run " + g.role,
				"preopen_ports": []int32{8080}, "batch_timeout_sec": 60, "created_at": t.created,
			}, want{table: "kernel_groups", key: values{"id": id}, values: values{
				"session_id": session, "role": g.role, "replica_count": g.replicas, "shmem": 134217728,
				"startup_command": "run " + g.role, "preopen_ports": []int32{8080}, "image_id": nil,
				"image_name": "cr.example.com/s/python:3.13", "architecture": "x86_64", "bootstrap_script": "echo " + g.role,
			}}),
			plainRow(label+" environ", "kernel_group_environ", values{"kernel_group_id": id, "key": "FROM_GROUP", "value": g.role},
				want{table: "kernel_group_environ", key: values{"kernel_group_id": id}, values: values{"key": "FROM_GROUP", "value": g.role}}),
			plainRow(label+" slot", "kernel_group_resource_slots", values{"kernel_group_id": id, "slot_name": "cpu", "quantity": 3},
				want{table: "kernel_group_resource_slots", key: values{"kernel_group_id": id}, values: values{
					"resource_slot_type_id": slotType("cpu"), "quantity": 3,
				}}),
		)
	}
	return rows
}

// storedMountArea is the mounts of the kernel groups v1 stored, which refer to a folder.
func storedMountArea() area {
	rows := []row{}
	for _, s := range testSessions() {
		if !s.grouped {
			continue
		}
		for _, role := range []string{"main", "sub"} {
			id := storedGroupID(s.n, role)
			rows = append(rows, plainRow("mount of the group "+id, "kernel_group_vfolder_mounts", values{
				"kernel_group_id": id, "vfolder_id": vfID(vfFolderKind, vfTeamData), "vfsubpath": "sub/" + role,
				"mount_destination": "/home/work/team", "mount_perm": "ro",
			}, want{table: "kernel_group_vfolder_mounts", key: values{"kernel_group_id": id}, values: values{
				"vfolder_id": vfID(vfFolderKind, vfTeamData), "subpath": "sub/" + role,
				"mount_destination": "/home/work/team", "mount_perm": "ro",
			}}))
		}
	}
	return area{name: "session_stored_mounts", rows: rows}
}
