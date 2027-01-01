package migrate_test

import (
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const deviceModelReadStep = "device_model_read"

const publicDeviceModelPreset = `SELECT string_agg(p.permission::text, ',') FROM public.role_permission_presets p
	JOIN public.role_presets rp ON rp.id = p.role_preset_id WHERE rp.name = 'public_member' AND p.entity_type = 'device_model'`

type rolePresetSeedFile struct {
	Items []struct {
		Permissions map[string][]string `yaml:"permissions"`
	} `yaml:"items"`
}

// The preset public_member of an existing installation and its role get READ of the device
// models, as the seed file has it. A preset of another name stays.
func TestMigration0098DeviceModelReadGoesToThePublicMember(t *testing.T) {
	t.Parallel()
	db := openBefore(t, deviceModelReadStep)
	preset := queryID(t, db, `INSERT INTO public.role_presets (name, scope_type, scope_id, updated_at)
		SELECT 'public_member', 'global', id, '2020-01-01' FROM public.global_entities WHERE name = 'public' RETURNING id`)
	other := queryID(t, db, `INSERT INTO public.role_presets (name, scope_type, scope_id, updated_at)
		SELECT 'public_other', 'global', id, '2020-01-01' FROM public.global_entities WHERE name = 'public' RETURNING id`)
	mustExec(t, db, `INSERT INTO public.roles (name, source, scope_type, scope_id, role_preset_id, updated_at)
		SELECT 'public_member', 'system', 'global', id, $1, '2020-01-01' FROM public.global_entities WHERE name = 'public'`, preset)

	mustUpThrough(t, db, deviceModelReadStep)

	wantText(t, db, "1", publicDeviceModelPreset)
	wantText(t, db, "device_model:1:true", `SELECT string_agg(p.entity_type || ':' || p.permission || ':' || p.all_fields::text, ',')
		FROM public.permissions p JOIN public.roles r ON r.id = p.role_id WHERE r.role_preset_id IS NOT NULL`)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.role_permission_presets WHERE role_preset_id = '`+other+`'`)
	wantText(t, db, "true", `SELECT (updated_at > '2021-01-01')::text FROM public.role_presets WHERE id = '`+preset+`'`)

	data, err := os.ReadFile("../../../../seeds/manager/role_preset/public-member.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var file rolePresetSeedFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Items) != 1 || strings.Join(file.Items[0].Permissions["device_model"], ",") != "read" {
		t.Fatalf("the seed file gives device_model %+v, want read", file)
	}
}

// An installation with no preset has no row to change.
func TestMigration0098DeviceModelReadOnAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	db := openThrough(t, deviceModelReadStep)
	wantText(t, db, "0", `SELECT (SELECT count(*) FROM public.permissions WHERE entity_type = 'device_model')
		+ (SELECT count(*) FROM public.role_permission_presets WHERE entity_type = 'device_model')`)
}
