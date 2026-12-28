package deploymentstore_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// A revision preset saved before the name rule gives a revision no name the runtime refuses.
func TestASavedPresetEnvironNameIsRefusedInTheMergedRevision(t *testing.T) {
	e := newEnv(t)
	for name, environ := range map[string]string{"refused": `{"A=B":"s3cret"}`, "taken": `{"a.b":"x"}`} {
		in := e.modelComponent(t, "model").Create
		preset := e.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts, environ)
			VALUES ($1, $2, 1, $3, '{}', $4) RETURNING id`, e.variant, name+suffix(), in.Revision.ImageID.UUID(), environ)
		id := entity.NewID[entity.DeploymentPresetKind](preset)
		in.Revision.PresetID = &id
		in.Revision.Environ = json.RawMessage(`{"KEY":"value"}`)
		_, err := e.store.CreateModel(e.admin, in, noFile())
		kind, _ := errcode.KindOf(err)
		switch {
		case name == "taken" && err != nil:
			t.Errorf("a.b: %v", err)
		case name == "refused" && (kind != errcode.InvalidInput || !strings.Contains(err.Error(), `"A=B"`) || strings.Contains(err.Error(), "s3cret")):
			t.Errorf("err = %v, want invalid input that names A=B", err)
		}
	}
}
