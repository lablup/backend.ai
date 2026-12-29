package main

import "testing"

// TestVFolderMigrateStops changes one value of the data to one the migrations of the volumes and
// the folders stop on, and checks that the run names it.
func TestVFolderMigrateStops(t *testing.T) {
	t.Parallel()
	data := vfID(vfFolderKind, vfData)
	gone := vfID(vfFolderKind, vfGoneFolder)
	autoMount := vfID(vfAutoMountKind, 1)
	folder := func(set string) string { return "UPDATE public.vfolders SET " + set + " WHERE id = '" + data + "'" }
	checkStops(t, map[string]stopCase{
		"host with no proxy": {version: 24, sql: []string{folder("host = 'nocolon'")}, want: []string{"without a colon", data, "nocolon"}},
		"volume name too long": {
			version: 24,
			sql:     []string{folder("host = 'local:' || repeat('v', 65)")},
			want:    []string{"longer than 64 characters", data},
		},
		"volume name on two proxies": {version: 24, sql: []string{folder("host = 'other:vf-vol1'")}, want: []string{"vf-vol1 on the proxies local, other"}},
		"unknown host permission": {
			version: 24,
			sql:     []string{`UPDATE public.domains SET allowed_vfolder_hosts = '{"local:vf-vol1": ["root"]}' WHERE name = 'vf-domain'`},
			want:    []string{"8 permissions", "vf-domain", "root"},
		},
		"capabilities of another shape": {
			version: 24,
			sql:     []string{`UPDATE public.storage_backend_types SET capabilities = '{"supported": "vfolder"}' WHERE name = 'vf-xfs'`},
			want:    []string{"capabilities", "vf-xfs"},
		},
		"unknown usage exposure": {
			version: 24,
			sql:     []string{`UPDATE public.storage_volumes SET usage_exposure = '{"exposed": ["files"]}' WHERE name = 'vf-vol1'`},
			want:    []string{"usage_exposure", "vf-vol1"},
		},
		"unknown holding status": {
			version: 24,
			sql:     []string{"UPDATE public.storage_volume_service_holdings SET status = 'broken' WHERE storage_volume_id = '" + vfVolume1ID + "'"},
			want:    []string{vfServiceID, vfVolume1ID, "broken"},
		},
		"status with no counterpart": {version: 28, sql: []string{folder("status = 'frozen'")}, want: []string{data, "frozen"}},
		"folder of a user with no group": {
			version: 28,
			sql:     []string{folder(`ownership_type = 'user', "group" = NULL`)},
			want:    []string{"personal project", data},
		},
		"folder of a user in another project": {
			version: 28,
			sql:     []string{folder(`name = 'strayed', ownership_type = 'user', "group" = '` + vfTeam + `'`)},
			want:    []string{"personal project", data},
		},
		"folder of a missing project": {
			version: 28,
			sql:     []string{folder(`"group" = '33480000-0000-7000-8000-0000000002ff'`)},
			want:    []string{"project is missing", data},
		},
		"folder mount permission": {version: 28, sql: []string{folder("default_mount_permission = 'admin'")}, want: []string{"mount permission", data, "admin"}},
		"auto mount permission": {
			version: 28,
			sql:     []string{"UPDATE public.vfolder_auto_mounts SET mount_permission = 'admin' WHERE id = '" + autoMount + "'"},
			want:    []string{"auto mount", autoMount, "admin"},
		},
		"mount policy permission": {
			version: 28,
			sql:     []string{"UPDATE public.vfolder_user_mount_policies SET permission = 'admin' WHERE vfolder_id = '" + data + "'"},
			want:    []string{"mount policy", data, vfMember, "admin"},
		},
		"auto mount of a domain": {
			version: 28,
			sql: []string{
				"UPDATE public.vfolder_auto_mounts SET scope_type = 'domain', scope_id = '" + vfDomainID + "' WHERE id = '" + autoMount + "'",
			},
			want: []string{"neither a project nor a user", autoMount},
		},
		"model card of a deleted folder": {
			version: 28,
			sql: []string{`INSERT INTO public.model_cards (name, vfolder, domain, project, creator, access_level)
VALUES ('card', '` + gone + `', 'vf-domain', '` + vfTeam + `', '` + vfOwner + `', 'internal')`},
			want: []string{"model card", gone},
		},
		"quota scope of a domain": {
			version: 110,
			sql:     []string{folder("quota_scope_id = 'domain:" + vfDomainID + "'")},
			want:    []string{"quota_scope_id", data},
		},
		"quota scope in upper case": {
			version: 110,
			sql:     []string{folder("quota_scope_id = 'project:ABCDEF00-3348-7000-8000-000000000211'")},
			want:    []string{"quota_scope_id", data},
		},
	})
}
