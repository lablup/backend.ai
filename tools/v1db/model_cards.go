package main

import (
	"fmt"
	"strings"
)

// The model cards of v1 with their resource requirements. The values and their ranges are from
// 26.10.3:
//   - models/model_card/row.py (a creator that cannot be purged, the name unique in a domain and a
//     project) and creators.py (a card is created in its project and its creator)
//   - common/dto/manager/v2/model_card/request.py (the lengths, the access levels public and
//     internal) and api/adapters/model_card/adapter.py (the domain is that of the creator unless
//     given)
//
// A card of a delete-complete folder stops 0028 (vfolders_stop_test.go). 0050 moves the cards.

// testModelCard is one model card of v1.
type testModelCard struct {
	n               int
	name            string
	project         int
	domain          string
	folder, creator string
	access          string
	set             values
	// slots are the minimum quantities of cpu and mem, nil for a card with no requirement.
	slots []float64
}

func (c testModelCard) id() string { return fmt.Sprintf("33516000-0000-7000-8000-%012d", c.n) }

func testModelCards() []testModelCard {
	data, team, trashed := vfID(vfFolderKind, vfMemberData), vfID(vfFolderKind, vfData), vfID(vfFolderKind, 7)
	full := values{
		"author": strings.Repeat("a", 256), "title": strings.Repeat("t", 512), "model_version": strings.Repeat("v", 64),
		"description": "설명 🚀", "task": strings.Repeat("k", 128), "category": strings.Repeat("c", 128),
		"architecture": strings.Repeat("h", 128), "license": strings.Repeat("l", 128), "readme": strings.Repeat("# made up\n", 4096),
		"framework": []string{"made", "프레임워크"}, "label": []string{"", "made-up"},
	}
	return []testModelCard{
		{n: 1, name: "card", project: 4, domain: "default", folder: data, creator: vfOwner, access: "public", set: full, slots: []float64{0, 1 << 34}},
		{n: 2, name: "minimal", project: 4, domain: "default", folder: data, creator: vfGoneUser, access: "internal"},
		{n: 3, name: strings.Repeat("m", 512), project: 4, domain: "default", folder: vfID(vfFolderKind, 16), creator: vfAdmin, access: "internal", slots: []float64{0.5, 0}},
		{n: 4, name: "모델 🚀", project: 4, domain: "default", folder: team, creator: vfOwner, access: "public",
			set: values{"description": "", "framework": []string{}}},
		// The same name in a project of another domain.
		{n: 5, name: "card", project: 3, domain: "other-domain", folder: data, creator: vfOwner, access: "internal"},
		{n: 6, name: "of-a-trashed-folder", project: 4, domain: "default", folder: trashed, creator: vfOwner, access: "internal"},
		// A superadmin of another domain who names none gives the card their own.
		{n: 7, name: "of-another-domain", project: 4, domain: "vf-domain", folder: data, creator: vfAdmin, access: "internal"},
	}
}

func (c testModelCard) rows() []row {
	id, project := c.id(), testID(projectKind, c.project)
	v := values{
		"id": id, "name": c.name, "vfolder": c.folder, "domain": c.domain, "project": project, "creator": c.creator,
		"access_level": c.access, "created_at": pvCreatedAt,
	}
	after := values{
		"name": c.name, "vfolder_id": c.folder, "project_id": project, "creator_id": c.creator, "access_level": c.access,
		"created_at": pvCreatedAt, "author": nil, "title": nil, "model_version": nil, "description": nil, "task": nil,
		"category": nil, "architecture": nil, "license": nil, "readme": nil, "framework": []string{}, "label": []string{},
	}
	for k, x := range c.set {
		v[k], after[k] = x, x
	}
	label := fmt.Sprintf("model card %d", c.n)
	rows := []row{{name: label, table: "model_cards", values: v, want: []want{{table: "model_cards", key: values{"id": id}, values: after}}}}
	rows = append(rows, entityRows(label, "model_card", id, project, c.creator)...)
	for i, quantity := range c.slots {
		slot := []string{"cpu", "mem"}[i]
		rows = append(rows, row{
			name: slot + " requirement of " + label, table: "model_card_resource_requirements",
			values: values{"model_card_id": id, "slot_name": slot, "min_quantity": quantity},
			want: []want{{
				table: "model_card_resource_requirements",
				key: values{
					"model_card_id":         id,
					"resource_slot_type_id": ref{table: "resource_slot_types", column: "id", key: values{"slot_name": slot}},
				},
				values: values{"min_quantity": quantity},
			}},
		})
	}
	return rows
}

func modelCardArea() area {
	var rows []row
	for _, c := range testModelCards() {
		rows = append(rows, c.rows()...)
	}
	return area{name: "model_cards", rows: rows}
}
