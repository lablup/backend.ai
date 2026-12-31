package main

import (
	"fmt"
	"math"
	"strings"
)

// The runtime variants, the variant presets and the revision presets of v1. The values and their
// ranges are from 26.10.3:
//   - models/runtime_variant, runtime_variant_preset and deployment_revision_preset (row.py,
//     creators.py: each is created in the global and public scopes)
//   - common/dto/manager/v2 runtime_variant_preset and deployment_revision_preset request.py (the
//     value types, flag only for args, counts of 0 or more, a free cluster_mode of 16 characters)
//   - api/adapters/deployment_revision_preset/adapter.py, which stores strategy_spec as
//     model_dump of RollingUpdateSpec, so a rolling amount names count and percent with one null,
//     and resource_opts as a list, of which v1 takes the last entry of a name (revision_draft/reader.py)
//
// v1 has no foreign key from a preset to its runtime variant, so a preset can outlive it. 0048
// moves the variant presets and 0049 the revision presets.

const (
	pvVariant       = "33515000-0000-7000-8000-000000000001"
	pvMinimal       = "33515000-0000-7000-8000-000000000002"
	pvLongName      = "33515000-0000-7000-8000-000000000003"
	pvPurged        = "33515000-0000-7000-8000-0000000000ff"
	pvEnvPreset     = "33515000-0001-7000-8000-000000000001"
	pvFlagPreset    = "33515000-0001-7000-8000-000000000002"
	pvOrphanPreset  = "33515000-0001-7000-8000-0000000000ff"
	pvRevisionKind  = 2
	pvOrphanRevNo   = 90
	pvDeletedImgNo  = 91
	pvPurgedImgNo   = 92
	pvCreatedAt     = dpCreatedAt
	pvRevisionScope = "deployment_preset"
)

func pvRevisionID(n int) string {
	return fmt.Sprintf("33515000-%04d-7000-8000-%012d", pvRevisionKind, n)
}

// pvPublicRows are the graph rows of an entity created in the global and public scopes.
func pvPublicRows(label, entityType, id, gone string) []row {
	return vfGone(entityRows(label, entityType, id, globalID, publicID), gone)
}

func pvVariantRows() []row {
	// The shape of a definition with null keys, as a client that sends null leaves it.
	definition := values{"models": []any{values{
		"name": "made-up", "model_path": "/models",
		"service": values{"port": 8000, "start_command": []any{"made-up"}, "health_check": nil},
	}}}
	long := strings.Repeat("v", 128)
	var rows []row
	for _, c := range []struct {
		id, name    string
		description any
		reads       bool
		definition  values
	}{
		{pvVariant, "pv-full 변형 🚀", "설명 " + strings.Repeat("d", 4096), false, definition},
		{pvMinimal, "pv-minimal", nil, true, values{}},
		{pvLongName, long, "", false, values{"models": []any{}}},
	} {
		v := values{
			"id": c.id, "name": c.name, "description": c.description, "reads_vfolder_config_files": c.reads,
			"default_model_definition": c.definition, "created_at": pvCreatedAt, "updated_at": pvCreatedAt,
		}
		after := values{
			"name": c.name, "description": c.description, "reads_vfolder_config_files": c.reads,
			"default_model_definition": c.definition, "created_at": pvCreatedAt, "metrics_port": nil, "metrics_path": nil,
		}
		rows = append(rows, row{
			name: "variant " + c.id, table: "runtime_variants", values: v,
			want: []want{{table: "runtime_variants", key: values{"id": c.id}, values: after}},
		})
		rows = append(rows, pvPublicRows("variant "+c.id, "runtime_variant", c.id, "")...)
	}
	return rows
}

func pvVariantPresetRows() []row {
	slider := values{"ui_type": "slider", "slider": values{"min": 0, "max": 1, "step": 0.1}, "number": nil, "choices": nil, "text": nil}
	var rows []row
	for i, c := range []struct {
		id, variant, name, target, kind, key string
		set                                  values
		after                                values
	}{
		{id: pvEnvPreset, variant: pvVariant, name: "same", target: "env", kind: "str", key: "PV_ENV"},
		{id: pvFlagPreset, variant: pvVariant, name: "flag", target: "args", kind: "flag", key: "--pv-flag",
			set: values{"default_value": "true", "required": true}},
		{id: "33515000-0001-7000-8000-000000000003", variant: pvVariant, name: "int", target: "env", kind: "int", key: "PV_INT",
			set:   values{"default_value": "0", "category": "made", "display_name": "표시 이름", "description": "made up", "ui_option": slider, "added_version": "26.1.0", "deprecated_version": "27.0.0rc1"},
			after: values{"added_version_major": 26, "added_version_minor": 1, "added_version_patch": 0, "deprecated_version_major": 27, "deprecated_version_minor": 0, "deprecated_version_patch": 0}},
		{id: "33515000-0001-7000-8000-000000000004", variant: pvVariant, name: "float", target: "args", kind: "float", key: "--pv-float",
			set:   values{"default_value": "", "added_version": "25"},
			after: values{"added_version_major": 25, "added_version_minor": 0, "added_version_patch": 0}},
		{id: "33515000-0001-7000-8000-000000000005", variant: pvVariant, name: strings.Repeat("n", 256), target: "env", kind: "bool",
			key: strings.Repeat("K", 256), set: values{"default_value": strings.Repeat("v", 512), "category": strings.Repeat("c", 64), "display_name": strings.Repeat("d", 256)}},
		// The same name in another variant.
		{id: "33515000-0001-7000-8000-000000000006", variant: pvMinimal, name: "same", target: "env", kind: "str", key: "PV_ENV"},
		{id: pvOrphanPreset, variant: pvPurged, name: "orphan", target: "env", kind: "str", key: "PV_ORPHAN"},
	} {
		v := values{
			"id": c.id, "runtime_variant": c.variant, "name": c.name, "rank": (i + 1) * 100, "preset_target": c.target,
			"value_type": c.kind, "key": c.key, "created_at": pvCreatedAt,
		}
		after := values{
			"runtime_variant_id": c.variant, "name": c.name, "rank": (i + 1) * 100, "preset_target": c.target, "value_type": c.kind,
			"key": c.key, "required": false, "default_value": nil, "category": nil, "display_name": nil, "description": nil,
			"ui_option": nil, "added_version": nil, "deprecated_version": nil, "added_version_major": nil,
			"deprecated_version_major": nil, "created_at": pvCreatedAt,
		}
		for k, x := range c.set {
			v[k], after[k] = x, x
		}
		for k, x := range c.after {
			after[k] = x
		}
		found, gone := want{table: "runtime_variant_presets", key: values{"id": c.id}, values: after}, ""
		if c.variant == pvPurged {
			gone = "0048 deletes a preset of a runtime variant that does not exist"
			found = want{table: found.table, key: found.key, gone: gone}
		}
		rows = append(rows, row{name: "variant preset " + c.id, table: "runtime_variant_presets", values: v, want: []want{found}})
		rows = append(rows, pvPublicRows("variant preset "+c.id, "runtime_variant_preset", c.id, gone)...)
	}
	return rows
}

// v1RevisionPreset is one revision preset of v1 and what differs in v2.
type v1RevisionPreset struct {
	n             int
	name, variant string
	image         string
	// set is the columns of v1 that are copied, convert the ones v2 reads differently.
	set, after values
	// otherOption says that the preset has a resource option v2 does not start a deployment with.
	otherOption bool
}

func (p v1RevisionPreset) id() string { return pvRevisionID(p.n) }

// gone says that 0049 deletes the preset: its runtime variant or its image does not exist.
func (p v1RevisionPreset) gone() bool { return p.variant == pvPurged || p.image == pvPurged }

// strategy is the strategy and the settings of p in v2.
func (p v1RevisionPreset) strategy() (string, any) {
	strategy, settings := "rolling", any(values{})
	if s, ok := p.after["strategy"].(string); ok {
		strategy = s
	}
	if s, ok := p.after["strategy_settings"]; ok {
		settings = s
	}
	return strategy, settings
}

func v1RevisionPresets() []v1RevisionPreset {
	amount := func(count, percent any) values { return values{"count": count, "percent": percent} }
	list := []v1RevisionPreset{
		// Every column the API leaves out takes the default of v1.
		{name: "defaults"},
		{name: "rolling-counts",
			set:   values{"deployment_strategy": "ROLLING", "deployment_strategy_spec": values{"max_surge": amount(2, nil), "max_unavailable": amount(0, nil)}},
			after: values{"strategy_settings": values{"max_surge": values{"count": 2}, "max_unavailable": values{"count": 0}}}},
		{name: "rolling-percents",
			set:   values{"deployment_strategy": "ROLLING", "deployment_strategy_spec": values{"max_surge": amount(nil, 0.5), "max_unavailable": amount(nil, 0.0)}},
			after: values{"strategy_settings": values{"max_surge": values{"percent": 0.5}, "max_unavailable": values{"percent": 0.0}}}},
		{name: "blue-green",
			set:   values{"deployment_strategy": "BLUE_GREEN", "deployment_strategy_spec": values{"auto_promote": true, "promote_delay_seconds": 30}},
			after: values{"strategy": "blue_green", "strategy_settings": values{"auto_promote": true, "promote_delay_seconds": 30}}},
		{name: "blue-green-empty", set: values{"deployment_strategy": "BLUE_GREEN", "deployment_strategy_spec": values{}},
			after: values{"strategy": "blue_green"}},
		{name: "full 프리셋 🚀",
			set: values{
				"description": strings.Repeat("설", 4096), "cluster_mode": "multi-node", "cluster_size": 2, "startup_command": "made-up",
				"bootstrap_script": "echo made-up", "environ": values{"PV_EMPTY": "", "PV_UNICODE": "값 🚀"}, "open_to_public": true,
				"replica_count": 3, "revision_history_limit": 5,
				"model_definition": values{"models": []any{values{"service": values{"port": 8001, "health_check": nil}}}},
			},
			after: values{"cluster_mode": "multi-node", "revision_history_limit": 5},
		},
		{name: "upper-case-mode", set: values{"cluster_mode": "MULTI_NODE", "open_to_public": false, "replica_count": 0},
			after: values{"cluster_mode": "multi-node"}},
		{name: "no-history-limit", set: values{"revision_history_limit": 0}, after: values{"revision_history_limit": math.MaxInt32}},
		// v1 takes the last entry of a name.
		{name: "repeated-options",
			set: values{"resource_opts": []any{
				values{"name": "shmem", "value": "64m"}, values{"name": "shmem", "value": "1g"},
			}},
			after: values{"resource_opts": values{"shmem": "1g"}},
		},
		// Only shmem starts a deployment of v2; the upgrade keeps the others as they are.
		{name: "other-option", set: values{"resource_opts": []any{values{"name": "made", "value": ""}}},
			after: values{"resource_opts": values{"made": ""}}, otherOption: true},
		// The same name in another variant.
		{name: "defaults", variant: pvMinimal},
		{name: strings.Repeat("r", 256), variant: pvLongName},
	}
	for i := range list {
		list[i].n = i + 1
	}
	list = append(list,
		v1RevisionPreset{n: pvOrphanRevNo, name: "of-a-purged-variant", variant: pvPurged},
		v1RevisionPreset{n: pvDeletedImgNo, name: "of-a-deleted-image", image: imageID(3)},
		v1RevisionPreset{n: pvPurgedImgNo, name: "of-a-purged-image", image: pvPurged},
	)
	for i := range list {
		if list[i].variant == "" {
			list[i].variant = pvVariant
		}
		if list[i].image == "" {
			list[i].image = imageID(1)
		}
	}
	return list
}

func (p v1RevisionPreset) rows(rank int) []row {
	const why = "0049 deletes a preset of a runtime variant or an image that does not exist"
	id := p.id()
	v := values{
		"id": id, "runtime_variant": p.variant, "name": p.name, "rank": rank, "image_id": p.image, "created_at": pvCreatedAt,
	}
	strategy, settings := p.strategy()
	after := values{
		"runtime_variant_id": p.variant, "name": p.name, "rank": rank, "image_id": p.image, "created_at": pvCreatedAt,
		"strategy": strategy, "strategy_settings": settings, "model_definition": p.set["model_definition"],
		"startup_command": p.set["startup_command"], "bootstrap_script": p.set["bootstrap_script"], "description": p.set["description"],
		"cluster_mode": "single-node", "cluster_size": 1, "resource_opts": values{}, "environ": values{}, "replica_count": 1,
		"ingress_frontends_specified": false, "revision_history_limit": nil,
	}
	for k, x := range p.set {
		v[k] = x
		// 0146 makes a list of one frontend of the setting.
		if k == "open_to_public" {
			after["ingress_frontends_specified"] = true
		}
		if k == "environ" || k == "cluster_size" || k == "replica_count" {
			after[k] = x
		}
	}
	for k, x := range p.after {
		after[k] = x
	}
	found, gone := want{table: "deployment_revision_presets", key: values{"id": id}, values: after}, ""
	if p.gone() {
		gone = why
		found = want{table: found.table, key: found.key, gone: gone}
	}
	label := "revision preset " + id
	rows := []row{{name: label, table: "deployment_revision_presets", values: v, want: []want{found}}}
	if public, ok := p.set["open_to_public"].(bool); ok && !p.gone() {
		rows[0].want = append(rows[0].want, pvFrontend(id, public))
	}
	return append(rows, pvPublicRows(label, pvRevisionScope, id, gone)...)
}

// pvFrontend is the ingress frontend 0146 makes of the public setting of the preset id.
func pvFrontend(id string, public bool) want {
	purpose := "authenticated"
	if public {
		purpose = "public"
	}
	return want{
		table: "deployment_revision_preset_ingress_frontends", key: values{"deployment_revision_preset_id": id, "position": 1},
		values: values{"target_port": nil, "ingress_gateway_group_id": ref{
			table: "ingress_gateway_groups", column: "id", key: values{"purpose": purpose, "is_default": true},
		}},
	}
}

// pvZeroSlot is a slot type a preset asks none of. v1 takes a quantity of 0.
const pvZeroSlot = "pv.device"

// pvZeroSlotRows are the slot type and the presets that ask 0 of it.
func pvZeroSlotRows() []row {
	rows := []row{{
		name: "slot type " + pvZeroSlot, table: "resource_slot_types",
		values: values{"slot_name": pvZeroSlot, "slot_type": "count"},
		want:   []want{{table: "resource_slot_types", key: values{"slot_name": pvZeroSlot}, values: values{"slot_type": "count"}}},
	}}
	for _, p := range v1RevisionPresets() {
		if p.name != "rolling-counts" && p.name != "full 프리셋 🚀" {
			continue
		}
		rows = append(rows, row{
			name: pvZeroSlot + " slot of preset " + p.id(), table: "preset_resource_slots",
			values: values{"preset_id": p.id(), "slot_name": pvZeroSlot, "quantity": 0},
			want: []want{{
				table: "deployment_revision_preset_resource_slots",
				key: values{
					"deployment_revision_preset_id": p.id(),
					"resource_slot_type_id":         ref{table: "resource_slot_types", column: "id", key: values{"slot_name": pvZeroSlot}},
				},
				gone: "0049 deletes a slot of quantity 0",
			}},
		})
	}
	return rows
}

// pvSlotAndValueRows are the slots and the variant preset values of the revision presets.
func pvSlotAndValueRows() []row {
	var rows []row
	for _, p := range v1RevisionPresets() {
		for _, s := range []struct {
			slot     string
			quantity float64
		}{{"cpu", 0.5}, {"mem", 1 << 30}} {
			found := want{
				table: "deployment_revision_preset_resource_slots",
				key: values{
					"deployment_revision_preset_id": p.id(),
					"resource_slot_type_id":         ref{table: "resource_slot_types", column: "id", key: values{"slot_name": s.slot}},
				},
				values: values{"quantity": s.quantity},
			}
			if p.gone() {
				found = want{table: found.table, key: values{"deployment_revision_preset_id": p.id()}, gone: "0049 deletes the slots with their preset"}
			}
			rows = append(rows, row{
				name: s.slot + " slot of preset " + p.id(), table: "preset_resource_slots",
				values: values{"preset_id": p.id(), "slot_name": s.slot, "quantity": s.quantity}, want: []want{found},
			})
		}
	}
	return rows
}

// pvValues are the preset_values of the revision preset of n, and the rows v2 keeps of them.
func pvValues(n int) ([]any, []want) {
	id := pvRevisionID(n)
	entry := func(preset, value string) values { return values{"preset_id": preset, "value": value} }
	kept := func(preset, value string) want {
		return want{
			table: "deployment_revision_preset_values", key: values{"deployment_revision_preset_id": id, "runtime_variant_preset_id": preset},
			values: values{"value": value},
		}
	}
	lost := func(preset string) want {
		return want{
			table: "deployment_revision_preset_values", key: values{"deployment_revision_preset_id": id, "runtime_variant_preset_id": preset},
			gone: "0049 moves no value of a preset that does not exist",
		}
	}
	return []any{
			entry(pvEnvPreset, "first"), entry(pvFlagPreset, "true"), entry(pvOrphanPreset, "of a preset 0048 deletes"),
			entry(pvPurged, "of no preset"), entry(pvEnvPreset, "마지막 🚀"),
		},
		[]want{kept(pvEnvPreset, "마지막 🚀"), kept(pvFlagPreset, "true"), lost(pvOrphanPreset), lost(pvPurged)}
}

func presetArea() area {
	rows := append(pvVariantRows(), pvVariantPresetRows()...)
	for i, p := range v1RevisionPresets() {
		r := p.rows((i + 1) * 100)
		// The preset with every column has the preset values.
		if p.name == "full 프리셋 🚀" {
			entries, wants := pvValues(p.n)
			r[0].values["preset_values"] = entries
			r[0].want = append(r[0].want, wants...)
		}
		rows = append(rows, r...)
	}
	rows = append(rows, pvSlotAndValueRows()...)
	return area{name: "presets", rows: append(rows, pvZeroSlotRows()...)}
}
