package main

import "testing"

// TestPresetMigrateStops changes one value of the data to one the migrations of the presets and the
// model cards stop on, and checks that the run names it.
func TestPresetMigrateStops(t *testing.T) {
	t.Parallel()
	preset := pvRevisionID(1)
	card := testModelCards()[0].id()
	variantPreset := func(set string) string {
		return "UPDATE public.runtime_variant_presets SET " + set + " WHERE id = '" + pvEnvPreset + "'"
	}
	revision := func(set string) string {
		return "UPDATE public.deployment_revision_presets SET " + set + " WHERE id = '" + preset + "'"
	}
	cards := func(set string) string { return "UPDATE public.model_cards SET " + set + " WHERE id = '" + card + "'" }
	stop := func(version int, sql, id string) stopCase {
		return stopCase{version: version, sql: []string{sql}, want: []string{id}}
	}
	checkStops(t, map[string]stopCase{
		"preset target":          stop(48, variantPreset("preset_target = 'made-up'"), pvEnvPreset),
		"value type":             stop(48, variantPreset("value_type = 'made-up'"), pvEnvPreset),
		"flag of env":            stop(48, variantPreset("value_type = 'flag'"), pvEnvPreset),
		"image that is not":      stop(49, revision("image_id = '"+pvPurged+"'"), preset),
		"cluster mode":           stop(49, revision("cluster_mode = 'made-up'"), preset),
		"options not a list":     stop(49, revision("resource_opts = '{}'"), preset),
		"values not a list":      stop(49, revision("preset_values = '{}'"), preset),
		"cluster size of 0":      stop(49, revision("cluster_size = 0"), preset),
		"negative replicas":      stop(49, revision("replica_count = -1"), preset),
		"strategy spec":          stop(49, revision("deployment_strategy_spec = '[]'"), preset),
		"negative slot quantity": stop(49, "UPDATE public.preset_resource_slots SET quantity = -1 WHERE preset_id = '"+preset+"'", "defaults"),
		// v1 keeps the name unique in a domain and a project, so two domains give one project two.
		"two cards of one name": stop(50, `INSERT INTO public.model_cards (name, vfolder, domain, project, creator, access_level)
SELECT name, vfolder, 'other-domain', project, creator, access_level FROM public.model_cards WHERE id = '`+card+`'`, card),
		"access level": stop(50, cards("access_level = 'made-up'"), card),
		"negative requirement": stop(50,
			"UPDATE public.model_card_resource_requirements SET min_quantity = -1 WHERE model_card_id = '"+card+"'", "card"),
	})
}
