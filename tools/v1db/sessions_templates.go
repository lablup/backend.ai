package main

import (
	"fmt"
	"time"
)

// The session templates of v1. The documents are from 26.10.3:
// data/session_template/types.py (TaskTemplate, ClusterTemplate, which store every key) and
// models/session_template/creators.py (created in its user and, when it has one, its project).
// An earlier version stored a document without the keys it did not set. 0021 changes them.

func templateTestID(n int) string { return fmt.Sprintf("33500000-0000-7000-8040-%012x", n) }

// testTemplate is one template and what it becomes.
type testTemplate struct {
	n                  int
	name               any
	kind, user, domain string
	project, active    any
	doc, after         values
	groups             []testTemplateGroup
}

type testTemplateGroup struct {
	role               string
	replicas           int
	image, shmem       any
	startup, bootstrap any
	environ            map[string]string
	slots              map[string]int
	mounts             []values
	agent              string
	// droppedMounts and droppedSlots are the destinations and the quantities that no row holds.
	droppedMounts []string
	droppedSlots  []int
}

// templateImage is the image of the image area that a template names.
func templateImage() (string, string) {
	for _, r := range imageArea().rows {
		if r.table == "images" && r.values["id"] == imageID(defaultKernelImage) {
			return fmt.Sprint(r.values["name"]), fmt.Sprint(r.values["architecture"])
		}
	}
	return "", ""
}

func testTemplates() []testTemplate {
	image, arch := templateImage()
	gitBootstrap := "echo hi\nCWD=$(pwd)\ngit clone 'https://example.com/made-up/repo' -b 'main' 'repo'\n" +
		"cd 'repo'\ngit checkout 'abc123'\ncd \"$CWD\""
	full := values{
		"api_version": "6.0", "kind": "task_template", "metadata": values{"name": "tpl-data", "tag": "made-up"},
		"spec": values{
			"session_type": "batch", "scaling_group": "s-fifo", "agent_list": []any{"s-agent-alive", "s-agent-made-up"},
			"kernel": values{
				"image": "cr.example.com/s/gone:1", "architecture": "x86_64", "git": nil,
				"environ": values{"A": "한글", "EMPTY": ""}, "run": values{"bootstrap": "echo", "startup_command": "python"},
			},
			"resources": values{"cpu": "2", "mem": "4g", "shmem": "64m", "made.up": "1"},
			"mounts":    values{"data/raw/./x": "input", "trashed": "/bin-trash", "gone": nil, "data/../..": nil},
		},
	}
	git := values{
		"api_version": "6.0", "kind": "taskTemplate", "metadata": values{"name": "tpl-git", "tag": nil},
		"spec": values{
			"session_type": "interactive", "scaling_group": "s-deleted", "agent_list": nil, "resources": nil, "mounts": values{},
			"kernel": values{
				"image": image, "architecture": arch, "environ": nil,
				"run": values{"bootstrap": "ZWNobyBoaQ==", "startup_command": nil},
				"git": values{
					"repository": "https://example.com/made-up/repo", "branch": "main", "commit": "abc123", "dest_dir": nil,
					"credential": values{"username": "made-up", "password": "test-template-git"},
				},
			},
		},
	}
	return []testTemplate{
		{n: 1, name: "tpl-data", kind: "TASK", user: vfOwner, domain: "vf-domain", project: vfOwnerProject, active: true,
			doc: full,
			after: values{"name": "tpl-data", "session_type": "batch", "cluster_mode": "single-node", "tag": "made-up",
				"resource_group_id": groupTestID(1), "state": "ready", "deleted_at": nil},
			groups: []testTemplateGroup{{
				role: "main", replicas: 1, shmem: 64 << 20, startup: "python", bootstrap: "echo",
				environ: map[string]string{"A": "한글", "EMPTY": ""}, slots: map[string]int{"cpu": 2, "mem": 4 << 30},
				// The folder data of the owner is the one that is not being purged, and the one in the
				// trash is the only one of its name.
				mounts: []values{
					{"vfolder_id": vfID(vfFolderKind, vfData), "subpath": "raw/x", "mount_destination": "/home/work/input"},
					{"vfolder_id": vfID(vfFolderKind, 7), "subpath": ".", "mount_destination": "/bin-trash"},
				},
				agent: agentTestID(1),
				// The path that leaves its folder, the folder the owner cannot reach and the slot that does
				// not exist, whose quantity is 1.
				droppedMounts: []string{"/home/work/data", "/home/work/gone"}, droppedSlots: []int{1},
			}}},
		// No name, no project and no key that was not set, as an earlier version wrote it.
		{n: 2, kind: "TASK", user: seedUserID, domain: seedDomain, active: nil,
			doc: values{"api_version": "6.0", "kind": "task_template", "metadata": values{"name": "tpl-old"},
				"spec": values{"kernel": values{"image": image}}},
			after: values{"name": "tpl-old", "session_type": "interactive", "cluster_mode": "single-node", "tag": nil,
				"resource_group_id": nil, "state": "deleted", "project_id": nil},
			groups: []testTemplateGroup{{role: "main", replicas: 1, image: imageID(defaultKernelImage)}}},
		{n: 3, name: "tpl-git", kind: "TASK", user: seedUserID, domain: seedDomain, project: seedProjectID, active: false,
			doc:    git,
			after:  values{"name": "tpl-git", "session_type": "interactive", "resource_group_id": nil, "state": "deleted"},
			groups: []testTemplateGroup{{role: "main", replicas: 1, image: imageID(defaultKernelImage), bootstrap: gitBootstrap}}},
		{n: 4, name: "tpl-cluster", kind: "CLUSTER", user: seedUserID, domain: seedDomain, project: seedProjectID, active: true,
			doc: values{"api_version": "6.0", "kind": "cluster_template", "mode": "multi-node", "metadata": values{"name": "tpl-cluster"},
				"spec": values{"environ": values{"C": "1"}, "mounts": values{}, "nodes": []any{
					values{"role": "main", "replicas": 1, "session_template": templateTestID(3)},
					values{"role": "worker", "replicas": 2, "session_template": templateTestID(2)},
				}}},
			after: values{"name": "tpl-cluster", "session_type": "interactive", "cluster_mode": "multi-node", "state": "ready"},
			groups: []testTemplateGroup{
				{role: "main", replicas: 1, image: imageID(defaultKernelImage), bootstrap: gitBootstrap, environ: map[string]string{"C": "1"}},
				{role: "worker", replicas: 2, image: imageID(defaultKernelImage), environ: map[string]string{"C": "1"}},
			}},
	}
}

func sessionTemplateArea() area {
	rows := []row{}
	domains := map[string]string{seedDomain: seedDomainID, "vf-domain": vfDomainID}
	const made = ago(200 * time.Hour)
	for _, t := range testTemplates() {
		id := templateTestID(t.n)
		label := fmt.Sprintf("template %d", t.n)
		after := values{"user_id": t.user, "project_id": t.project, "created_at": made, "updated_at": made}
		after["domain_id"] = domains[t.domain]
		for k, v := range t.after {
			after[k] = v
		}
		r := plainRow(label, "session_templates", values{
			"id": id, "name": t.name, "type": t.kind, "user_uuid": t.user, "domain_name": t.domain,
			"group_id": t.project, "is_active": t.active, "template": t.doc, "created_at": made,
		}, want{table: "session_templates", key: values{"id": id}, values: after})
		for _, g := range t.groups {
			r.want = append(r.want, templateGroupWants(id, g)...)
		}
		rows = append(rows, r)
		scopes := []string{t.user}
		if p, ok := t.project.(string); ok {
			scopes = append(scopes, p)
		}
		rows = append(rows, entityRows(label, "session_template", id, scopes...)...)
	}
	return area{name: "session_templates", rows: rows}
}

func templateGroupWants(template string, g testTemplateGroup) []want {
	key := values{"session_template_id": template, "role": g.role}
	group := ref{table: "session_template_kernel_groups", column: "id", key: key}
	wants := []want{{table: "session_template_kernel_groups", key: key, values: values{
		"replica_count": g.replicas, "image_id": g.image, "shmem": g.shmem,
		"startup_command": g.startup, "bootstrap_script": g.bootstrap,
	}}}
	for k, v := range g.environ {
		wants = append(wants, want{table: "session_template_kernel_group_environ",
			key: values{"kernel_group_id": group, "key": k}, values: values{"value": v}})
	}
	for slot, quantity := range g.slots {
		wants = append(wants, want{table: "session_template_kernel_group_resource_slots",
			key: values{"kernel_group_id": group, "resource_slot_type_id": slotType(slot)}, values: values{"quantity": quantity}})
	}
	for _, m := range g.mounts {
		wants = append(wants, want{table: "session_template_kernel_group_vfolder_mounts",
			key: values{"kernel_group_id": group, "mount_destination": m["mount_destination"]}, values: m})
	}
	for _, destination := range g.droppedMounts {
		wants = append(wants, want{table: "session_template_kernel_group_vfolder_mounts",
			key: values{"kernel_group_id": group, "mount_destination": destination}, gone: "0021 leaves the mount out"})
	}
	for _, quantity := range g.droppedSlots {
		wants = append(wants, want{table: "session_template_kernel_group_resource_slots",
			key: values{"kernel_group_id": group, "quantity": quantity}, gone: "0021 leaves a slot that does not exist out"})
	}
	if g.agent != "" {
		// The one relation of the template, so the agent that does not exist has none.
		wants = append(wants, want{table: "session_template_agent_relations",
			key: values{"session_template_id": template}, values: values{"agent_id": g.agent}})
	}
	return wants
}
