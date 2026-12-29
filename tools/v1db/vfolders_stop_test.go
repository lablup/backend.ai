package main

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// TestVFolderMigrateStops changes one value of the data to one the migrations of the volumes and
// the folders stop on, and checks that the run names it.
func TestVFolderMigrateStops(t *testing.T) {
	t.Parallel()
	data := vfID(vfFolderKind, vfData)
	gone := vfID(vfFolderKind, vfGoneFolder)
	autoMount := vfID(vfAutoMountKind, 1)
	folder := func(set string) string { return "UPDATE public.vfolders SET " + set + " WHERE id = '" + data + "'" }
	for name, c := range map[string]struct {
		sql  []string
		want []string
	}{
		// 0024
		"host with no proxy": {[]string{folder("host = 'nocolon'")}, []string{"without a colon", data, "nocolon"}},
		"volume name too long": {
			[]string{folder("host = 'local:' || repeat('v', 65)")},
			[]string{"longer than 64 characters", data},
		},
		"volume name on two proxies": {[]string{folder("host = 'other:vf-vol1'")}, []string{"vf-vol1 on the proxies local, other"}},
		"unknown host permission": {
			[]string{`UPDATE public.domains SET allowed_vfolder_hosts = '{"local:vf-vol1": ["root"]}' WHERE name = 'vf-domain'`},
			[]string{"8 permissions", "vf-domain", "root"},
		},
		"capabilities of another shape": {
			[]string{`UPDATE public.storage_backend_types SET capabilities = '{"supported": "vfolder"}' WHERE name = 'vf-xfs'`},
			[]string{"capabilities", "vf-xfs"},
		},
		"unknown usage exposure": {
			[]string{`UPDATE public.storage_volumes SET usage_exposure = '{"exposed": ["files"]}' WHERE name = 'vf-vol1'`},
			[]string{"usage_exposure", "vf-vol1"},
		},
		"unknown holding status": {
			[]string{"UPDATE public.storage_volume_service_holdings SET status = 'broken' WHERE storage_volume_id = '" + vfVolume1ID + "'"},
			[]string{vfServiceID, vfVolume1ID, "broken"},
		},
		// 0028
		"status with no counterpart": {[]string{folder("status = 'frozen'")}, []string{data, "frozen"}},
		"folder of a user with no group": {
			[]string{folder(`ownership_type = 'user', "group" = NULL`)},
			[]string{"personal project", data},
		},
		"folder of a user in another project": {
			[]string{folder(`name = 'strayed', ownership_type = 'user', "group" = '` + vfTeam + `'`)},
			[]string{"personal project", data},
		},
		"folder of a missing project": {
			[]string{folder(`"group" = '33480000-0000-7000-8000-0000000002ff'`)},
			[]string{"project is missing", data},
		},
		"folder mount permission": {[]string{folder("default_mount_permission = 'admin'")}, []string{"mount permission", data, "admin"}},
		"auto mount permission": {
			[]string{"UPDATE public.vfolder_auto_mounts SET mount_permission = 'admin' WHERE id = '" + autoMount + "'"},
			[]string{"auto mount", autoMount, "admin"},
		},
		"mount policy permission": {
			[]string{"UPDATE public.vfolder_user_mount_policies SET permission = 'admin' WHERE vfolder_id = '" + data + "'"},
			[]string{"mount policy", data, vfMember, "admin"},
		},
		"auto mount of a domain": {
			[]string{
				"INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '" + vfDomainID + "')",
				"UPDATE public.vfolder_auto_mounts SET scope_type = 'domain', scope_id = '" + vfDomainID + "' WHERE id = '" + autoMount + "'",
			},
			[]string{"neither a project nor a user", autoMount},
		},
		"model card of a deleted folder": {
			[]string{`INSERT INTO public.model_cards (name, vfolder, domain, project, creator, access_level)
VALUES ('card', '` + gone + `', 'vf-domain', '` + vfTeam + `', '` + vfOwner + `', 'internal')`},
			[]string{"model card", gone},
		},
		// 0110
		"quota scope of a domain": {
			[]string{folder("quota_scope_id = 'domain:" + vfDomainID + "'")},
			[]string{"quota_scope_id", data},
		},
		"quota scope in upper case": {
			[]string{folder("quota_scope_id = 'project:ABCDEF00-3348-7000-8000-000000000211'")},
			[]string{"quota_scope_id", data},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := dbtest.NewEmpty(t)
			ddl, err := readSchema(schemaDir(), freshSchema)
			if err != nil {
				t.Fatal(err)
			}
			loadRows(t, pool, target{schema: freshSchema, ddl: ddl, areas: areas(), now: time.Now()})
			for _, q := range c.sql {
				if _, err := pool.Exec(t.Context(), q); err != nil {
					t.Fatal(err)
				}
			}
			sqlDB := stdlib.OpenDBFromPool(pool)
			t.Cleanup(func() { _ = sqlDB.Close() })
			err = migrate.UpFS(t.Context(), sqlDB, after0001(t))
			if err == nil {
				t.Fatal("the migrations did not stop")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not name %q: %v", want, err)
				}
			}
		})
	}
}
