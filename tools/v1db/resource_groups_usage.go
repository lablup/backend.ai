package main

import (
	"fmt"
	"maps"
)

// The usage records, the usage buckets and the fair shares of v1. The values are from 26.10.3:
// models/resource_usage_history/row.py, models/fair_share/row.py, common/types.py
// (ResourceSlot.to_json, which writes quantities as strings) and
// repositories/resource_usage_history/db_source/db_source.py, which writes a bucket of one day with
// decay_unit_days 1 and a usage_bucket_entries row for each slot. A bucket of no usage has no entry
// (alembic 12b02ba4d44b). The records and buckets keep the ids of targets that were deleted.
// 0039 and 0040 change them.

func usageTestID(n int) string { return fmt.Sprintf("33500000-0000-7000-8050-%012x", n) }

const (
	// usageGoneProjectID, usageGoneGroupID and usageGoneDomain are targets that were deleted.
	usageGoneProjectID = "33500000-0000-7000-8099-000000000002"
	usageGoneGroupID   = "33500000-0000-7000-8099-000000000003"
	usageGoneDomain    = "s-gone-domain"
	// removedSlot is a slot of an old usage that resource_slot_types no longer has.
	removedSlot = "made.shares"
	// usageDay is the day of the buckets, long after the domain of the data was made.
	usageDay      = daysAgo(30)
	lookbackStart = daysAgo(44)
)

func usageArea() area {
	rows := append(recordRows(), bucketRows()...)
	// 0040 adds the slot of the old usage as a slot type that is not enabled, in the public scope.
	node := ref{table: "virtual_entities", column: "id", key: values{"entity_type": "resource_slot_type", "entity_id": slotType(removedSlot)}}
	rows[0].want = append(rows[0].want,
		want{table: "resource_slot_types", key: values{"slot_name": removedSlot}, values: values{"slot_type": "count", "enabled": false}},
		want{table: "entity_memberships", key: values{"virtual_entity_id": nodeID(publicID), "member_entity_id": node}},
		want{table: "scope_bindings", key: values{"virtual_entity_id": node, "scope_entity_id": nodeID(globalID)}},
	)
	return area{name: "resource_groups_usage", rows: append(rows, fairShareRows()...)}
}

// recordRows is one record of five minutes for each shape of its usage.
func recordRows() []row {
	rows := []row{}
	for i, r := range []struct {
		domain, project string
		usage           values
		slots           map[string]int
	}{
		{seedDomain, seedProjectID, values{"cpu": "600", "mem": "1073741824"}, map[string]int{"cpu": 600, "mem": 1 << 30}},
		{usageGoneDomain, usageGoneProjectID, values{"cpu": "1", removedSlot: "2"}, map[string]int{"cpu": 1, removedSlot: 2}},
		{seedDomain, seedProjectID, values{}, nil},
		{seedDomain, seedProjectID, values{"cpu": nil, "mem": "5"}, map[string]int{"mem": 5}},
	} {
		id := usageTestID(i + 1)
		domain := any(seedDomainID)
		if r.domain == usageGoneDomain {
			// The one id 0040 gives the deleted domain, which its bucket takes too.
			domain = ref{table: "domain_usage_buckets", column: "domain_id", key: values{"id": usageTestID(12)}}
		}
		start, end := ago(10*60e9), ago(5*60e9)
		row := plainRow(fmt.Sprintf("usage record %d", i+1), "kernel_usage_records", values{
			"id": id, "kernel_id": kernelTestID(1), "session_id": sessionTestID(1), "user_uuid": seedUserID, "project_id": r.project,
			"domain_name": r.domain, "resource_group": "s-fifo", "resource_group_id": groupTestID(1),
			"period_start": start, "period_end": end, "resource_usage": r.usage,
		}, want{table: "kernel_usage_records", key: values{"id": id}, values: values{
			"user_id": seedUserID, "project_id": r.project, "domain_id": domain, "resource_group_id": groupTestID(1),
			"period_start": start, "period_end": end,
		}})
		for _, slot := range []string{"cpu", "mem", removedSlot} {
			if _, ok := r.usage[slot]; !ok {
				continue
			}
			key := values{"kernel_usage_record_id": id, "resource_slot_type_id": slotType(slot)}
			if quantity, ok := r.slots[slot]; ok {
				row.want = append(row.want, want{table: "kernel_usage_record_slots", key: key, values: values{"resource_usage": quantity}})
			} else {
				row.want = append(row.want, want{table: "kernel_usage_record_slots", key: key, gone: "a slot of a null value is skipped"})
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// testBucket is a bucket of one day of a level.
type testBucket struct {
	n                   int
	level, domain       string
	usage, capacity     int
	entries, hasRemoved bool
}

func bucketRows() []row {
	rows := []row{}
	for _, b := range []testBucket{
		{n: 11, level: "domain", domain: seedDomain, usage: 600, capacity: 64, entries: true},
		{n: 12, level: "domain", domain: usageGoneDomain, usage: 3, capacity: 8, entries: true, hasRemoved: true},
		{n: 13, level: "project", domain: seedDomain, usage: 600, capacity: 64, entries: true},
		{n: 14, level: "user", domain: seedDomain, usage: 600, capacity: 64, entries: true},
		// A bucket of no usage has no entry.
		{n: 15, level: "user", domain: usageGoneDomain},
	} {
		id := usageTestID(b.n)
		day := usageDay
		if b.n == 15 {
			day = daysAgo(29)
		}
		usage, capacity := values{}, values{}
		v := values{
			"id": id, "domain_name": b.domain, "resource_group": "s-fifo", "resource_group_id": groupTestID(1),
			"period_start": day, "period_end": day, "decay_unit_days": 1, "resource_usage": usage, "capacity_snapshot": capacity,
		}
		after := values{"resource_group_id": groupTestID(1), "period_start": day, "period_end": day}
		if b.domain == seedDomain {
			after["domain_id"] = seedDomainID
		}
		if b.level != "domain" {
			v["project_id"], after["project_id"] = seedProjectID, seedProjectID
			// The domain of the project is the one of its bucket.
			after["domain_id"] = seedDomainID
		}
		if b.level == "user" {
			v["user_uuid"], after["user_id"] = seedUserID, seedUserID
		}
		table := b.level + "_usage_buckets"
		r := plainRow(fmt.Sprintf("%s bucket %d", b.level, b.n), table, v, want{table: table, key: values{"id": id}, values: after})
		slots := b.level + "_usage_bucket_slots"
		if !b.entries {
			r.want = append(r.want, want{table: slots, key: values{"usage_bucket_id": id}, gone: "a bucket of no usage holds no slot"})
			rows = append(rows, r)
			continue
		}
		names := []string{"cpu"}
		if b.hasRemoved {
			names = append(names, removedSlot)
		}
		for _, slot := range names {
			usage[slot], capacity[slot] = fmt.Sprint(b.usage), fmt.Sprint(b.capacity)
			r.want = append(r.want, want{table: slots, key: values{"usage_bucket_id": id, "resource_slot_type_id": slotType(slot)},
				values: values{"resource_usage": b.usage, "capacity": b.capacity}})
		}
		rows = append(rows, r)
		for _, slot := range names {
			// 0040 drops the table, so the want is that of the slot rows.
			entry := values{"bucket_id": id, "bucket_type": b.level, "slot_name": slot, "resource_usage": b.usage, "capacity": b.capacity}
			rows = append(rows, plainRow(fmt.Sprintf("entry %d %s", b.n, slot), "usage_bucket_entries", entry,
				want{table: slots, key: values{"usage_bucket_id": id, "resource_slot_type_id": slotType(slot)}}))
		}
	}
	return rows
}

// testShare is a fair share of a level. A field left empty takes the target of the data.
type testShare struct {
	n                     int
	level                 string
	group, groupName      string
	domain, project, user string
	weight                any
	usage                 values
	slots                 map[string]float64
	weights               values
	gone                  string
}

func fairShareRows() []row {
	rows := []row{}
	for _, s := range []testShare{
		{n: 21, level: "domain", weight: "2.5", usage: values{"cpu": "12.5", "made.gone": "1"}, slots: map[string]float64{"cpu": 12.5}, weights: values{"cpu": "3"}},
		{n: 22, level: "domain", group: groupTestID(1), groupName: "s-fifo", usage: values{}},
		{n: 23, level: "domain", group: usageGoneGroupID, groupName: "s-deleted", usage: values{}, gone: "the resource group does not exist"},
		{n: 24, level: "domain", domain: usageGoneDomain, usage: values{}, gone: "the domain does not exist"},
		{n: 25, level: "project", weight: "1", usage: values{"cpu": "7", "mem": nil}, slots: map[string]float64{"cpu": 7}},
		{n: 26, level: "project", project: usageGoneProjectID, usage: values{}, gone: "the project does not exist"},
		{n: 27, level: "user", weight: "0.5", usage: values{"mem": "1024"}, slots: map[string]float64{"mem": 1024}},
		{n: 28, level: "user", user: "33500000-0000-7000-8099-000000000004", usage: values{}, gone: "the user does not exist"},
	} {
		if s.group == "" {
			s.group, s.groupName = groupTestID(2), "s-lifo"
		}
		if s.domain == "" {
			s.domain = seedDomain
		}
		if s.project == "" {
			s.project = seedProjectID
		}
		if s.user == "" {
			s.user = seedUserID
		}
		if s.weights == nil {
			s.weights = values{}
		}
		id := usageTestID(s.n)
		made := ago(30 * 24 * 3600e9)
		v := values{
			"id": id, "resource_group": s.groupName, "resource_group_id": s.group, "domain_name": s.domain, "weight": s.weight,
			"fair_share_factor": "0.5", "normalized_usage": "0.25", "total_decayed_usage": s.usage, "resource_weights": s.weights,
			"last_calculated_at": made, "lookback_start": lookbackStart, "lookback_end": usageDay,
			"half_life_days": 3, "lookback_days": 14, "decay_unit_days": 7,
		}
		after := values{
			"resource_group_id": s.group, "weight": s.weight, "fair_share_factor": "0.5", "normalized_usage": "0.25",
			"last_calculated_at": made, "lookback_start": lookbackStart, "lookback_end": usageDay,
		}
		switch s.level {
		case "domain":
			after["domain_id"] = seedDomainID
		case "project":
			v["project_id"], after["project_id"] = s.project, s.project
		case "user":
			v["user_uuid"], v["project_id"], v["scheduling_rank"] = s.user, s.project, 1
			after["user_id"], after["project_id"], after["scheduling_rank"] = s.user, s.project, 1
		}
		table := s.level + "_fair_shares"
		w := want{table: table, key: values{"id": id}, values: maps.Clone(after)}
		if s.gone != "" {
			w.values, w.gone = nil, "0039 deletes a fair share when "+s.gone
		}
		r := plainRow(fmt.Sprintf("%s fair share %d", s.level, s.n), table, v, w)
		slots := s.level + "_fair_share_slots"
		for slot, quantity := range s.slots {
			r.want = append(r.want, want{table: slots, key: values{"fair_share_id": id, "resource_slot_type_id": slotType(slot)},
				values: values{"decayed_usage": quantity}})
		}
		if s.n == 21 {
			r.want = append(r.want, want{table: "resource_slot_types", key: values{"slot_name": "made.gone"},
				gone: "0039 drops the usage of a slot that does not exist"})
		}
		rows = append(rows, r)
	}
	return rows
}
