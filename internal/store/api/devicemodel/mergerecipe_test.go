package devicemodelstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// A generic configuration has a support for a device that was marked. It assigns no device:
// "unsupported" and an assignment both win over it.
func TestMergeWithTheMarksOfAGenericConfiguration(t *testing.T) {
	const (
		named       = "named"
		generic     = "generic"
		unsupported = "unsupported"
	)
	cases := map[string]struct {
		target, source, want string
	}{
		"target unsupported, source marked": {target: unsupported, source: generic, want: unsupported},
		"target marked, source unsupported": {target: generic, source: unsupported, want: unsupported},
		"target marked, source assigned":    {target: generic, source: named, want: named},
		"target assigned, source marked":    {target: named, source: generic, want: named},
		"both marked":                       {target: generic, source: generic, want: generic},
	}
	e := newEnv(t)
	r := newRefs(t, e)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			target := e.add(t, deviceModelRow{name: name + " target", memory: 100})
			source := e.add(t, deviceModelRow{name: name + " source", memory: 100})
			recipe, revision := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
			configurations := map[string]uuid.UUID{named: uuid.Must(uuid.NewV7()), generic: uuid.Must(uuid.NewV7())}
			r.exec(t, `INSERT INTO recipes (id, name, kind, scope_type) VALUES ($1, $2::text, 'session', 'public')`, recipe, name)
			r.exec(t, `INSERT INTO recipe_revisions (id, recipe_id, number) VALUES ($1, $2, 1)`, revision, recipe)
			r.exec(t, `INSERT INTO recipe_configurations (id, revision_id, name, rank, device_condition) VALUES ($1, $2, 'n', 1, 'named')`,
				configurations[named], revision)
			r.exec(t, `INSERT INTO recipe_configurations (id, revision_id, name, rank, device_condition, min_device_memory)
				VALUES ($1, $2, 'g', 2, 'generic', 1)`, configurations[generic], revision)
			support := func(device devicemodelentity.DeviceModelID, kind string) {
				if kind == unsupported {
					r.exec(t, `INSERT INTO recipe_device_supports (revision_id, device_model_id, status, reason) VALUES ($1, $2, 'unsupported', 'x')`,
						revision, device.UUID())
					return
				}
				r.exec(t, `INSERT INTO recipe_device_supports (revision_id, configuration_id, device_model_id) VALUES ($1, $2, $3)`,
					revision, configurations[kind], device.UUID())
			}
			support(target, c.target)
			support(source, c.source)

			if _, err := e.store.Merge(e.admin, devicemodel.MergeInput{TargetID: target, SourceID: source}); err != nil {
				t.Fatal(err)
			}
			if n := r.count(t, `SELECT count(*) FROM recipe_device_supports WHERE revision_id = $1`, revision); n != 1 {
				t.Fatalf("supports = %d, want 1", n)
			}
			query, arg := `configuration_id = $3`, any(configurations[c.want])
			if c.want == unsupported {
				query, arg = `status = $3`, unsupported
			}
			if n := r.count(t, `SELECT count(*) FROM recipe_device_supports WHERE revision_id = $1
				AND device_model_id = $2 AND `+query, revision, target.UUID(), arg); n != 1 {
				t.Errorf("support of the target of %s = %d rows, want 1", c.want, n)
			}
		})
	}
}
