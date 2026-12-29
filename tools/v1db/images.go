package main

import (
	"fmt"
	"strings"
	"time"
)

// The images and the aliases of v1. The values and their ranges are from 26.10.3:
// src/ai/backend/manager/models/image/row.py (columns, the resources trafaret, ImageAliasRow),
// src/ai/backend/manager/data/image/types.py (ImageStatus, ImageType),
// src/ai/backend/common/cli.py (MinMaxRange takes Infinity as a maximum) and
// data/image/types.py ResourceLimit (an infinite maximum is none).
// 0030 gives the lifecycle and the limits.
func imageArea() area {
	// A repository path of 255 characters and a tag of 128, the limits of a reference.
	longPath := "library/" + strings.Repeat("a", 247)
	images := []imageSeed{
		{n: 1, registry: 1, path: "library/python", tag: "3.13", arch: "x86_64", state: "ready"},
		{n: 2, registry: 1, path: "library/python", tag: "3.13", arch: "aarch64", state: "ready"},
		{n: 3, registry: 1, path: "library/python", tag: "3.12", arch: "x86_64", status: "DELETED", state: "deleted"},
		{n: 4, registry: 2, path: "team/tool", tag: "1", arch: "x86_64", state: "ready"},
		// Empty labels and resources.
		{n: 5, registry: 4, path: "library/ubuntu", tag: "24.04", arch: "x86_64", state: "ready"},
		{n: 6, registry: 4, path: longPath, tag: strings.Repeat("b", 128), arch: "x86_64", state: "ready"},
		{n: 7, registry: 4, path: "library/purging", tag: "1", arch: "x86_64", status: "PURGING", state: "purging"},
		{n: 8, registry: 4, path: "library/purge-error", tag: "1", arch: "x86_64", status: "PURGE_ERROR", state: "purging"},
		{
			n: 9, registry: 4, path: "library/committed", tag: "1", arch: "x86_64", state: "ready", creator: registryReaderID,
			labels: values{"ai.backend.customized-image.owner": "user:" + registryReaderID},
		},
		{n: 10, registry: 9, path: "base", arch: "x86_64", state: "ready", local: true},
		{
			n: 11, registry: 1, path: "library/limits", tag: "1", arch: "x86_64", state: "ready",
			labels: values{"ai.backend.kernelspec": "1"},
			resources: values{
				"cpu":         values{"min": "1", "max": nil},
				"mem":         values{"min": "256m", "max": "1g"},
				"cuda.shares": values{"min": "0.5", "max": "Infinity"},
			},
			limits: []imageLimit{{slot: "cpu", min: 1}, {slot: "mem", min: 256 << 20, max: 1 << 30}, {slot: "cuda.shares", min: 0.5}},
		},
	}
	var rows []row
	for _, i := range images {
		rows = append(rows, i.rows()...)
	}
	rows = append(rows,
		imageAliasRow(1, "python", imageID(1)),
		imageAliasRow(2, strings.Repeat("c", 256), imageID(2)),
		row{
			name: "alias without a name", table: "image_aliases",
			values: values{"id": registryFixedID(6, 3), "alias": nil, "image": imageID(1)},
			want:   []want{{table: "image_aliases", key: values{"id": registryFixedID(6, 3)}, gone: "0030 drops an alias row without an alias"}},
		},
	)
	return area{name: "images", rows: rows}
}

func imageID(n int) string { return registryFixedID(4, n) }

type imageSeed struct {
	n, registry int
	path, tag   string
	arch        string
	status      string
	state       string
	local       bool
	creator     string
	labels      values
	resources   values
	limits      []imageLimit
}

// imageLimit is a row of image_resource_limits; a max of 0 is none.
type imageLimit struct {
	slot     string
	min, max float64
}

// rows is the v1 row of i, its graph node owned and governed by its registry, and what they become.
func (i imageSeed) rows() []row {
	var host string
	var project any
	for _, r := range containerRegistries() {
		if r.n == i.registry {
			host, project = r.host, r.project
		}
	}
	name := host + "/" + i.path
	var tag any
	if i.tag != "" {
		name, tag = name+":"+i.tag, i.tag
	}
	status := i.status
	if status == "" {
		status = "ALIVE"
	}
	var desired any
	if i.state == "purging" {
		desired = "purged"
	}
	var creator any
	if i.creator != "" {
		creator = i.creator
	}
	id := imageID(i.n)
	v := values{
		"id": id, "name": name, "project": project, "image": i.path, "tag": tag, "registry": host,
		"registry_id": registryID(i.registry), "architecture": i.arch, "config_digest": "sha256:" + strings.Repeat("a", 64),
		"size_bytes": int64(1 << 33), "is_local": i.local, "type": "COMPUTE", "labels": registryOrEmpty(i.labels),
		"resources": registryOrEmpty(i.resources), "status": status, "customized": i.creator != "", "creator_id": creator,
		"created_at": ago(48 * time.Hour),
	}
	wants := []want{{table: "images", key: values{"id": id}, values: values{
		"name": name, "architecture": i.arch, "state": i.state, "desired_state": desired, "namespace_id": registryID(i.registry),
		"tag": tag, "labels": registryOrEmpty(i.labels), "size_bytes": int64(1 << 33), "creator_id": creator,
		"created_at": ago(48 * time.Hour),
	}}}
	for _, l := range i.limits {
		var max any
		if l.max != 0 {
			max = l.max
		}
		slot := ref{table: "resource_slot_types", column: "id", key: values{"slot_name": l.slot}}
		wants = append(wants, want{
			table:  "image_resource_limits",
			key:    values{"image_id": id, "resource_slot_type_id": slot},
			values: values{"min": l.min, "max": max},
		})
	}
	label := fmt.Sprintf("image %d %s", i.n, i.arch)
	node := registryFixedID(5, i.n)
	rows := []row{{name: label, table: "images", values: v, want: wants}}
	rows = append(rows, registryEntityNode{label, "image", "image", id, node}.rows()...)
	return append(rows,
		registryOwnRow(label+" in its registry", registryNode(i.registry), node),
		registryGovernRow(label+" governed by its registry", node, registryNode(i.registry)),
	)
}

func imageAliasRow(n int, alias, image string) row {
	id := registryFixedID(6, n)
	return row{
		name: fmt.Sprintf("alias %d", n), table: "image_aliases",
		values: values{"id": id, "alias": alias, "image": image},
		want:   []want{{table: "image_aliases", key: values{"id": id}, values: values{"alias": alias, "image_id": image}}},
	}
}
