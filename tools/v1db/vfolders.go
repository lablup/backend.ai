package main

import (
	"fmt"
	"strings"
	"time"
)

// The vfolders of v1 with their owners, shares, mount policies and auto mounts. The values and
// their ranges are from 26.10.3:
//   - src/ai/backend/manager/models/vfolder/row.py (columns, the unique name in a project, which
//     leaves out delete-complete and delete-error) and models/vfolder/creators.py (a personal folder
//     has ownership_type group, the user, and the quota scope of the user)
//   - data/vfolder/types.py (VFolderOperationStatus) and common/types.py (VFolderUsageMode,
//     VFolderMountPolicy and the spellings its _missing_ takes, MountPermission, QuotaScopeID)
//   - common/defs/__init__.py (names up to 64 characters by the API, 128 in the column)
//   - models/entity_share/row.py, data/entity_share/types.py and the permission bits of
//     common/data/permission/types.py. 26.10.3 has no vfolder_invitations table: the alembic
//     revision a7d0f5b3c841 drops it after c3f8a1d6e920 moved the pending ones to entity_shares
//   - models/virtual_entity and repositories/ops/v2/share/write.py for the graph rows
//
// 0028 moves the folders to projects, volumes and states, 0035 makes the assignments of the allowed
// hosts and 0110 fills the paths.

const (
	vfAdmin         = "33480000-0000-7000-8000-000000000101"
	vfOwner         = "33480000-0000-7000-8000-000000000102"
	vfMember        = "33480000-0000-7000-8000-000000000103"
	vfGoneUser      = "33480000-0000-7000-8000-000000000104"
	vfPurgedUser    = "33480000-0000-7000-8000-0000000001ff"
	vfOwnerProject  = "33480000-0000-7000-8000-000000000202"
	vfMemberProject = "33480000-0000-7000-8000-000000000203"
	vfGoneProject   = "33480000-0000-7000-8000-000000000204"
	vfTeam          = "33480000-0000-7000-8000-000000000211"
	vfClosed        = "33480000-0000-7000-8000-000000000212"
)

// The kinds of the ids vfID makes.
const (
	vfFolderKind = iota + 1
	vfShareKind
	vfAutoMountKind
	vfEdgeKind
)

// The times of the folders: the last change of the status, and of the row.
const (
	vfStatusChanged = ago(48 * time.Hour)
	vfUpdated       = ago(72 * time.Hour)
)

// vfID is the id of the n-th row of a kind. Its first digits differ between rows, as the path of a
// folder is cut out of them.
func vfID(kind, n int) string {
	return fmt.Sprintf("%08x-3348-7000-8%03x-%012x", uint32(n)*0x9e3779b9, kind, n)
}

// vfOwnerOf is who a folder belongs to: a project, and the user of a personal folder.
type vfOwnerOf struct{ project, user string }

func (o vfOwnerOf) quotaScope() string {
	if o.user != "" {
		return "user:" + o.user
	}
	return "project:" + o.project
}

// v1RelativePath is the folder main 26.10.3 made, relative to the root of the volume:
// QuotaScopeID.pathname (common/types.py) is the hex of the scope id, and mangle_vfpath
// (storage/volumes/abc.py) puts the hex of the folder id under it as 2, 2 and the rest.
func v1RelativePath(o vfOwnerOf, id string) string {
	_, scope, _ := strings.Cut(o.quotaScope(), ":")
	hex := strings.ReplaceAll(id, "-", "")
	return strings.ReplaceAll(scope, "-", "") + "/" + hex[0:2] + "/" + hex[2:4] + "/" + hex[4:]
}

// v1Folder is one vfolder of v1 and what it means in v2.
type v1Folder struct {
	n     int
	name  string
	owner vfOwnerOf
	// status is the one of v1, and state the one of v2, empty when the folder is gone.
	status, state string
	// host is `<proxy>:<volume>`. An unmanaged folder has a path and no volume.
	host, unmanaged string
	// mount is the default mount permission of v1, and mountAfter the one v2 reads.
	mount, mountAfter string
	usage             string
	// unchanged says that v1 wrote no status_changed.
	unchanged         bool
	maxFiles, maxSize any
}

func (f v1Folder) id() string { return vfID(vfFolderKind, f.n) }

// v1Folders are the folders of v1.
func v1Folders() []v1Folder {
	owner := vfOwnerOf{project: vfOwnerProject, user: vfOwner}
	member := vfOwnerOf{project: vfMemberProject, user: vfMember}
	team := vfOwnerOf{project: vfTeam}
	gone := vfOwnerOf{project: vfGoneProject, user: vfGoneUser}
	closed := vfOwnerOf{project: vfClosed}
	folders := []v1Folder{
		{name: "data", owner: owner, status: "ready", state: "ready", mount: "rw", mountAfter: "rw", maxFiles: 1000},
		{name: "data", owner: team, status: "performing", state: "ready", host: "nas:vf-vol2", mount: "ro", mountAfter: "ro", usage: "data", maxFiles: 0, maxSize: 0},
		{name: "data", owner: member, status: "cloning", state: "ready", host: "local:vf-undeclared", mount: "none", mountAfter: "none", usage: "model"},
		{name: ".local", owner: team, status: "mounted", state: "ready", mount: "wd", mountAfter: "rw"},
		// A creating folder of v1 gets no path: v2 makes an empty folder and the files of v1 stay
		// where they are. This is the current result, not the wanted one.
		{name: "making", owner: team, status: "creating", state: "creating", mount: "rw_delete", mountAfter: "rw"},
		{name: "broken", owner: team, status: "error", state: "failed", mount: "owner_perm", mountAfter: "rw"},
		{name: "trashed", owner: owner, status: "delete-pending", state: "deleted", mount: "read_write", mountAfter: "rw"},
		{name: "purging", owner: team, status: "delete-ongoing", state: "purging", mount: "read_only", mountAfter: "ro", unchanged: true},
		// The name of a folder whose purge failed is free again in its project.
		{name: "data", owner: owner, status: "delete-error", state: "purging", mount: "WD", mountAfter: "rw"},
		{name: "gone", owner: team, status: "delete-complete", mount: "rw"},
		{name: "data", owner: member, status: "delete-complete", mount: "rw"},
		{name: "unmanaged", owner: owner, status: "ready", state: "ready", unmanaged: "/mnt/x", mount: "rw", mountAfter: "rw"},
		{name: "unmanaged-host", owner: team, status: "ready", state: "ready", host: "local:vf-vol1", unmanaged: "/mnt/y", mount: "rw", mountAfter: "rw"},
		{name: "of-a-deleted-user", owner: gone, status: "ready", state: "ready", mount: "rw", mountAfter: "rw"},
		{name: "of-a-closed-project", owner: closed, status: "ready", state: "ready", mount: "rw", mountAfter: "rw"},
		{name: strings.Repeat("n", 128), owner: team, status: "ready", state: "ready", mount: "ro", mountAfter: "ro", usage: "model"},
	}
	for i := range folders {
		f := &folders[i]
		f.n = i + 1
		if f.usage == "" {
			f.usage = "general"
		}
		if f.host == "" && f.unmanaged == "" {
			f.host = "local:vf-vol1"
		}
	}
	return folders
}

// The folders other rows point at, by their place in v1Folders.
const (
	vfData       = 1
	vfTeamData   = 2
	vfLocal      = 4
	vfGoneFolder = 10
)

// vfolderRow is a folder of v1 and its row in v2. The creator of a folder of the member is a user
// that is gone.
func vfolderRow(f v1Folder) row {
	ownerUser, creator, creatorAfter := any(nil), vfAdmin, any(vfAdmin)
	if f.owner.user != "" {
		ownerUser = f.owner.user
	}
	if f.owner.user == vfMember {
		creator, creatorAfter = vfPurgedUser, nil
	}
	var changed, unmanaged, volume, path, desired, deletedAt any
	if !f.unchanged {
		changed = vfStatusChanged
	}
	if f.unmanaged != "" {
		unmanaged = f.unmanaged
	} else if f.state != "" {
		_, name, _ := strings.Cut(f.host, ":")
		volume = ref{table: "storage_volumes", column: "id", key: values{"name": name}}
		if f.state != "creating" {
			path = v1RelativePath(f.owner, f.id())
		}
	}
	if f.state == "purging" {
		desired = "purged"
	}
	if f.state == "purging" || f.state == "deleted" {
		deletedAt = vfStatusChanged
		if f.unchanged {
			deletedAt = vfUpdated
		}
	}
	after := want{table: "vfolders", key: values{"id": f.id()}, values: values{
		"name": f.name, "project_id": f.owner.project, "quota_scope_id": f.owner.quotaScope(), "storage_volume_id": volume,
		"unmanaged_path": unmanaged, "relative_path": path, "state": f.state, "desired_state": desired, "deleted_at": deletedAt,
		"usage_mode": f.usage, "default_mount_permission": f.mountAfter, "creator_id": creatorAfter,
	}}
	if f.state == "" {
		after = want{table: "vfolders", key: after.key, gone: "0028 deletes a folder that is delete-complete"}
	}
	return row{
		name: fmt.Sprintf("folder %d %s", f.n, f.status), table: "vfolders",
		values: values{
			"id": f.id(), "host": f.host, "domain_name": "vf-domain", "quota_scope_id": f.owner.quotaScope(), "name": f.name,
			"usage_mode": f.usage, "default_mount_permission": f.mount, "ownership_type": "group", "user": ownerUser,
			"group": f.owner.project, "creator_id": creator, "unmanaged_path": unmanaged, "cloneable": false,
			"status": f.status, "status_changed": changed, "updated_at": vfUpdated,
			"max_files": f.maxFiles, "max_size": f.maxSize,
		},
		want: []want{after},
	}
}

// vfNode is the id of the graph node of an entity.
func vfNode(entityID string) string { return "f" + entityID[1:] }

// vfGraphRows are the node of an entity, which owns and governs itself, and when parent is not
// empty, the edges of the parent that owns and governs it. The node goes with its entity.
func vfGraphRows(entityType, entityID, parent, gone string) []row {
	node := vfNode(entityID)
	rows := []row{{
		name: "node " + entityID, table: "virtual_entities",
		values: values{"id": node, "entity_type": entityType, "entity_id": entityID},
		want:   []want{{table: "virtual_entities", key: values{"entity_type": entityType, "entity_id": entityID}, gone: gone}},
	}}
	edges := [][2]string{{node, node}}
	if parent != "" {
		edges = append(edges, [2]string{vfNode(parent), node})
	}
	for _, e := range edges {
		member := values{"virtual_entity_id": e[0], "member_entity_id": e[1]}
		bound := values{"virtual_entity_id": e[1], "scope_entity_id": e[0]}
		rows = append(rows,
			row{name: "membership " + e[0] + " " + e[1], table: "entity_memberships", values: member,
				want: []want{{table: "entity_memberships", key: member, gone: gone}}},
			row{name: "binding " + e[1] + " " + e[0], table: "scope_bindings", values: bound,
				want: []want{{table: "scope_bindings", key: bound, gone: gone}}},
		)
	}
	return rows
}

// vfAccount is a user of the data and the id of its personal project.
type vfAccount struct{ id, project, name, role, status string }

// vfUserRows are a user, its personal project and their nodes.
func vfUserRows(u vfAccount) []row {
	id, project, name, role, status := u.id, u.project, u.name, u.role, u.status
	rows := []row{
		{
			name: "user " + name, table: "users",
			values: values{"uuid": id, "username": name, "email": name + "@example.com", "status": status, "role": role,
				"domain_name": "vf-domain", "domain_id": vfDomainID, "resource_policy": "default", "sudo_session_enabled": false},
			want: []want{{table: "users", key: values{"id": id}, values: values{"username": name,
				"storage_policy_id": ref{table: "storage_policies", column: "id", key: values{"name": "default"}}}}},
		},
		vfProjectRow(vfProject{id: project, name: name, kind: "personal", creator: id, hosts: values{}}),
	}
	rows = append(rows, vfGraphRows("user", id, "", "")...)
	return append(rows, vfGraphRows("project", project, "", "")...)
}

// vfProject is a project of the data.
type vfProject struct {
	id, name, kind string
	creator        any
	hosts          values
}

func vfProjectRow(p vfProject) row {
	id, name, kind, creator, hosts := p.id, p.name, p.kind, p.creator, p.hosts
	return row{
		name: "project " + name, table: "groups",
		values: values{"id": id, "name": name, "domain_name": "vf-domain", "type": kind, "creator_id": creator,
			"is_active": name != "vf-closed", "total_resource_slots": values{}, "allowed_vfolder_hosts": hosts,
			"dotfiles": []byte{0x90}, "resource_policy": "default"},
		want: []want{{table: "projects", key: values{"id": id}, values: values{"name": name, "type": kind,
			"storage_policy_id": ref{table: "storage_policies", column: "id", key: values{"name": "project-default"}}}}},
	}
}

// vfOwnerRows are the users and projects of the folders, and the hosts they allow.
func vfOwnerRows() []row {
	var rows []row
	rows = append(rows, vfUserRows(vfAccount{vfAdmin, "33480000-0000-7000-8000-000000000201", "vf-admin", "superadmin", "active"})...)
	rows = append(rows, vfUserRows(vfAccount{vfOwner, vfOwnerProject, "vf-owner", "user", "active"})...)
	rows = append(rows, vfUserRows(vfAccount{vfMember, vfMemberProject, "vf-member", "user", "active"})...)
	rows = append(rows, vfUserRows(vfAccount{vfGoneUser, vfGoneProject, "vf-deleted", "user", "deleted"})...)

	team := vfProjectRow(vfProject{id: vfTeam, name: "vf-team", kind: "general", hosts: values{
		"nas:vf-vol2":           []any{"mount-in-session", "download-file"},
		"local:vf-project-only": []any{},
	}})
	team.want = append(team.want, volumeHostAssignment(volumeAssignee{"project_storage_group_assignments", "project_id", vfTeam}, "vf-vol2",
		[]any{"download-file", "mount-in-session"})...)
	team.want = append(team.want, volumeHostAssignment(volumeAssignee{"project_storage_group_assignments", "project_id", vfTeam}, "vf-project-only", []any{})...)
	team.want = append(team.want, volumeOfHost("vf-project-only"), volumeOfHost("vf-undeclared"))
	rows = append(rows, team, vfProjectRow(vfProject{id: vfClosed, name: "vf-closed", kind: "general", hosts: values{}}))
	rows = append(rows, vfGraphRows("project", vfTeam, "", "")...)
	rows = append(rows, vfGraphRows("project", vfClosed, "", "")...)

	keypair := row{
		name: "keypair", table: "keypairs",
		values: values{"access_key": "AKIAVFOWNEREXAMPLE00", "secret_key": "test-secret", "is_active": true, "is_default": true,
			"user": vfOwner, "resource_policy": "vf-hosts"},
		want: volumeHostAssignment(volumeAssignee{"user_storage_group_assignments", "user_id", vfOwner}, "vf-vol1", []any{"create-vfolder"}),
	}
	keypair.want = append(keypair.want, volumeHostAssignment(volumeAssignee{"user_storage_group_assignments", "user_id", vfOwner}, "vf-policy-only", []any{"upload-file"})...)
	return append(rows, row{
		name: "keypair policy", table: "keypair_resource_policies",
		values: values{"name": "vf-hosts", "default_for_unspecified": "UNLIMITED", "total_resource_slots": values{},
			"max_concurrent_sessions": 1, "max_containers_per_session": 1, "idle_timeout": 3600,
			"allowed_vfolder_hosts": values{"local:vf-vol1": []any{"create-vfolder"}, "local:vf-policy-only": []any{"upload-file"}}},
		want: []want{volumeOfHost("vf-policy-only")},
	}, keypair)
}

// v1Share is an offer of a folder. recipient is the type and id of a scope, or empty for an offer
// to an address.
type v1Share struct {
	folder, permission               int
	status, recipient, recipientType string
	email                            string
	expires                          any
}

// vfShareRows are the offers in every status of v1. The accepted one lends the folder to the personal
// project of the member.
func vfShareRows() []row {
	const read, edit = 1, 1 | 2 | 8
	shares := []v1Share{
		{folder: vfData, permission: read, status: "pending", email: "invitee@example.com"},
		{folder: vfData, permission: edit, status: "accepted", recipientType: "user", recipient: vfMember},
		{folder: vfData, permission: read, status: "rejected", email: "no@example.com"},
		{folder: vfData, permission: edit, status: "canceled", email: "back@example.com"},
		{folder: vfData, permission: read, status: "revoked", recipientType: "user", recipient: vfGoneUser},
		{folder: vfTeamData, permission: read, status: "pending", recipientType: "project", recipient: vfClosed, expires: ago(time.Hour)},
		{folder: vfGoneFolder, permission: read, status: "pending", email: "invitee@example.com"},
	}
	folders := v1Folders()
	var rows []row
	for i, s := range shares {
		id, folder := vfID(vfShareKind, i+1), folders[s.folder-1].id()
		var recipientType, recipient, email, cap any = nil, nil, nil, s.permission
		if s.recipient != "" {
			recipientType, recipient = s.recipientType, s.recipient
		}
		if s.email != "" {
			email = s.email
		}
		v := values{"id": id, "sharer_user_id": vfOwner, "recipient_entity_type": recipientType, "recipient_entity_id": recipient,
			"recipient_email": email, "target_entity_type": "vfolder", "target_entity_id": folder, "permission_cap": cap,
			"expires_at": s.expires, "status": s.status}
		after := want{table: "entity_shares", key: values{"id": id}, values: v}
		gone := ""
		if s.folder == vfGoneFolder {
			gone = "0028 deletes the offers of a folder that is delete-complete"
			after = want{table: "entity_shares", key: after.key, gone: gone}
		}
		rows = append(rows, vfGraphRows("entity_share", id, folder, gone)...)
		rows = append(rows, row{name: fmt.Sprintf("share %d %s", i+1, s.status), table: "entity_shares", values: v, want: []want{after}})
	}
	lent := vfID(vfEdgeKind, 1)
	edge := values{"id": lent, "virtual_entity_id": vfNode(vfMemberProject), "member_entity_id": vfNode(folders[vfData-1].id()), "capped": true}
	rows = append(rows, row{name: "lent folder", table: "entity_memberships", values: edge,
		want: []want{{table: "entity_memberships", key: values{"id": lent}, values: edge}}})
	for _, bit := range []int{1, 2, 8} {
		key := values{"membership_id": lent, "permission": bit}
		rows = append(rows, row{name: fmt.Sprintf("lent bit %d", bit), table: "entity_membership_caps", values: key,
			want: []want{{table: "entity_membership_caps", key: key, values: values{"all_fields": true}}}})
	}
	return rows
}

// vfMountPolicyRows are the mount permissions of users on folders, in the spellings v1 reads.
func vfMountPolicyRows() []row {
	folders := v1Folders()
	var rows []row
	for i, p := range []struct {
		folder        int
		user          string
		before, after string
	}{
		{vfData, vfMember, "none", "none"},
		{vfTeamData, vfOwner, "ro", "ro"},
		{vfTeamData, vfMember, "wd", "rw"},
		{vfLocal, vfOwner, "rw", "rw"},
		{vfLocal, vfMember, "read_only", "ro"},
		{vfGoneFolder, vfMember, "rw", ""},
	} {
		folder := folders[p.folder-1].id()
		key := values{"vfolder_id": folder, "user_id": p.user}
		after := want{table: "vfolder_user_mount_policies", key: key, values: values{"permission": p.after}}
		if p.folder == vfGoneFolder {
			after = want{table: "vfolder_user_mount_policies", key: key, gone: "a policy goes with its folder"}
		}
		rows = append(rows, row{name: fmt.Sprintf("policy %d", i+1), table: "vfolder_user_mount_policies",
			values: values{"vfolder_id": folder, "user_id": p.user, "permission": p.before}, want: []want{after}})
	}
	return rows
}

// vfAutoMountRows are auto mounts of projects and users, one of them soft deleted.
func vfAutoMountRows() []row {
	folders := v1Folders()
	var rows []row
	for i, m := range []struct {
		scope, id, destination, before, after string
		folder                                int
		deleted                               bool
	}{
		{scope: "project", id: vfTeam, destination: ".local", before: "rw", after: "rw", folder: vfLocal},
		{scope: "user", id: vfOwner, destination: "datasets", before: "read_only", after: "ro", folder: vfData},
		{scope: "user", id: vfMember, destination: "team", before: "WD", after: "rw", folder: vfTeamData},
		{scope: "user", id: vfOwner, destination: "old", before: "ro", after: "ro", folder: vfTeamData, deleted: true},
		{scope: "project", id: vfTeam, destination: "gone", before: "rw", folder: vfGoneFolder},
	} {
		id, folder := vfID(vfAutoMountKind, i+1), folders[m.folder-1].id()
		var deletedAt any
		state := "ready"
		if m.deleted {
			deletedAt, state = vfStatusChanged, "deleted"
		}
		owner := values{"project_id": nil, "user_id": nil}
		owner[m.scope+"_id"] = m.id
		after := want{table: "vfolder_auto_mounts", key: values{"id": id}, values: values{
			"project_id": owner["project_id"], "user_id": owner["user_id"], "vfolder_id": folder,
			"mount_destination": m.destination, "mount_permission": m.after, "state": state, "deleted_at": deletedAt,
		}}
		gone := ""
		if m.folder == vfGoneFolder {
			gone = "an auto mount goes with its folder"
			after = want{table: "vfolder_auto_mounts", key: after.key, gone: gone}
		}
		rows = append(rows, vfGraphRows("vfolder_auto_mount", id, "", gone)...)
		rows = append(rows, row{name: fmt.Sprintf("auto mount %d", i+1), table: "vfolder_auto_mounts",
			values: values{"id": id, "scope_type": m.scope, "scope_id": m.id, "vfolder_id": folder,
				"mount_destination": m.destination, "mount_permission": m.before, "deleted_at": deletedAt},
			want: []want{after}})
	}
	return rows
}

func vfolderArea() area {
	rows := vfOwnerRows()
	for _, f := range v1Folders() {
		gone := ""
		if f.state == "" {
			gone = "0028 deletes a folder that is delete-complete"
		}
		rows = append(rows, vfolderRow(f))
		rows = append(rows, vfGraphRows("vfolder", f.id(), f.owner.project, gone)...)
	}
	rows = append(rows, vfShareRows()...)
	rows = append(rows, vfMountPolicyRows()...)
	rows = append(rows, vfAutoMountRows()...)
	return area{name: "vfolders", rows: rows}
}
