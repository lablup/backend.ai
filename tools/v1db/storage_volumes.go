package main

// The storage volumes of v1 and the allowed hosts that name them. The values and their ranges are
// from 26.10.3: src/ai/backend/manager/models/storage_volume/row.py (holding status: StorageAnomaly
// of common/data/storage/types.py, usage_exposure), storage_backend/row.py (capabilities),
// models/domain/row.py and models/project/row.py (allowed_vfolder_hosts, the permissions are
// VFolderHostPermission of common/types.py) and models/keypair/row.py. A host is
// `<proxy>:<volume>`, and one a service has not declared has no volume row in v1.
// 0024 makes the volumes, 0035 the storage groups, policies and assignments.

const (
	vfDomainID  = "33480000-0000-7000-8000-000000000001"
	vfBackendID = "33480000-0000-7000-8000-000000000011"
	vfTypeID    = "33480000-0000-7000-8000-000000000021"
	vfBareID    = "33480000-0000-7000-8000-000000000022"
	vfVolume1ID = "33480000-0000-7000-8000-000000000031"
	vfVolume2ID = "33480000-0000-7000-8000-000000000032"
	vfVolume3ID = "33480000-0000-7000-8000-000000000033"
	vfServiceID = "33480000-0000-7000-8000-000000000041"
)

// volumeHostPermissions are the eight VFolderHostPermission of v1, in the order of their names.
func volumeHostPermissions() []any {
	return []any{
		"create-vfolder", "delete-vfolder", "download-file", "invite-others", "modify-vfolder",
		"mount-in-session", "set-user-specific-permission", "upload-file",
	}
}

func storageVolumeArea() area {
	domain := domainRow("vf-domain", values{"id": vfDomainID, "allowed_vfolder_hosts": values{"local:vf-vol1": volumeHostPermissions()}},
		values{"id": vfDomainID, "state": "ready"})
	domain.want = append(domain.want, volumeHostAssignment(volumeAssignee{"domain_storage_group_assignments", "domain_id", vfDomainID},
		"vf-vol1", volumeHostPermissions())...)
	rows := []row{domain}
	rows = append(rows, entityRows("vf-domain", "domain", vfDomainID, globalID)...)
	rows = append(rows, []row{
		volumeBackendTypeRow(vfTypeID, "vf-xfs", values{"supported": []any{"vfolder", "quota", "metric"}}, []any{"metric", "quota", "vfolder"}),
		volumeBackendTypeRow(vfBareID, "vf-bare", values{}, []any{}),
		{
			name: "backend", table: "storage_backends",
			values: values{"id": vfBackendID, "name": "vf-backend", "storage_backend_type_id": vfTypeID},
			want: []want{{table: "storage_backends", key: values{"id": vfBackendID},
				values: values{"name": "vf-backend", "storage_backend_type_id": vfTypeID}}},
		},
		volumeRow(vfVolume1ID, "vf-vol1", values{"exposed": []any{"used_bytes", "percentage"}}, []any{"percentage", "used_bytes"}),
		volumeRow(vfVolume2ID, "vf-vol2", values{"exposed": []any{}}, []any{}),
		volumeRow(vfVolume3ID, "vf-vol3", values{"exposed": []any{"capacity_bytes"}}, []any{"capacity_bytes"}),
		{
			name: "service", table: "service_catalog",
			values: values{"id": vfServiceID, "service_group": "storage-proxy", "instance_id": "vf-proxy", "display_name": "vf-proxy",
				"version": "26.10.3", "status": "healthy", "startup_time": ago(0)},
			want: []want{{table: "service_catalog", key: values{"id": vfServiceID}}},
		},
		volumeHoldingRow(vfVolume1ID, "none", ago(0), "none"),
		volumeHoldingRow(vfVolume2ID, "detected", ago(0), "detected"),
		volumeHoldingRow(vfVolume3ID, "none", nil, nil),
		{
			name: "backend check", table: "service_storage_backend_status",
			values: values{"service_catalog_id": vfServiceID, "storage_backend_id": vfBackendID, "status_checked_at": ago(0)},
			want: []want{{table: "service_catalog_storage_backend_relations",
				key: values{"service_catalog_id": vfServiceID, "storage_backend_id": vfBackendID}, values: values{"checked_at": ago(0)}}},
		},
	}...)
	return area{name: "storage_volumes", rows: rows}
}

func volumeBackendTypeRow(id, name string, capabilities values, after []any) row {
	return row{
		name: "backend type " + name, table: "storage_backend_types",
		values: values{"id": id, "name": name, "capabilities": capabilities},
		want:   []want{{table: "storage_backend_types", key: values{"id": id}, values: values{"name": name, "capabilities": after}}},
	}
}

// volumeRow is a declared volume. It keeps its id and goes into the storage group of its name.
func volumeRow(id, name string, exposure values, after []any) row {
	return row{
		name: "volume " + name, table: "storage_volumes",
		values: values{"id": id, "name": name, "storage_backend_id": vfBackendID, "usage_exposure": exposure},
		want: []want{
			{table: "storage_volumes", key: values{"id": id}, values: values{
				"name": name, "storage_backend_id": vfBackendID, "usage_exposure": after, "state": "ready", "deleted_at": nil,
				"storage_group_id": ref{table: "storage_groups", column: "id", key: values{"name": name}},
			}},
			{table: "virtual_entities", key: values{"entity_type": "storage_volume", "entity_id": id}},
		},
	}
}

// volumeOfHost is a volume that only a host names: it gets a row with no backend.
func volumeOfHost(name string) want {
	return want{table: "storage_volumes", key: values{"name": name}, values: values{"storage_backend_id": nil, "state": "ready"}}
}

// volumeHoldingRow is what one service measured on one volume. An unchecked one has no anomaly.
func volumeHoldingRow(volume, status string, checked, anomaly any) row {
	return row{
		name: "holding " + volume, table: "storage_volume_service_holdings",
		values: values{"service_catalog_id": vfServiceID, "storage_volume_id": volume, "status": status, "status_checked_at": checked},
		want: []want{{table: "service_catalog_storage_volume_relations",
			key: values{"service_catalog_id": vfServiceID, "storage_volume_id": volume}, values: values{"anomaly": anomaly, "checked_at": checked}}},
	}
}

// volumeAssignee is an owner of host assignments: table is the assignment table and column the
// one of the owner.
type volumeAssignee struct{ table, column, owner string }

// volumeHostAssignment is the assignment of an owner to the storage group of a volume, and the
// operations of its policy.
func volumeHostAssignment(a volumeAssignee, volume string, permissions []any) []want {
	key := values{a.column: a.owner, "storage_group_id": ref{table: "storage_groups", column: "id", key: values{"name": volume}}}
	return []want{
		{table: a.table, key: key},
		{table: "storage_policies", key: values{"id": ref{table: a.table, column: "storage_policy_id", key: key}},
			values: values{"permissions": permissions}},
	}
}
