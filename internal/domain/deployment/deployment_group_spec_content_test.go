package deployment_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// A merge of device models rewrites the stored values of a waiting component: the mark of a
// complete content and its empty command stay, and a component with no mark gets none.
func TestReplacingADeviceModelKeepsTheStoredContent(t *testing.T) {
	from := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	to := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	for name, content := range map[string]*deployment.RevisionContent{
		"complete": {UseSudo: true, ImageCommand: []string{}}, "unknown command": {}, "no content": nil,
	} {
		t.Run(name, func(t *testing.T) {
			model := from
			raw, err := json.Marshal(deployment.DeploymentGroupSpec{Revision: deployment.DeploymentGroupRevisionSpec{DeviceModelID: &model, Content: content}})
			if err != nil {
				t.Fatal(err)
			}
			var spec deployment.DeploymentGroupSpec
			if err := json.Unmarshal(raw, &spec); err != nil {
				t.Fatal(err)
			}
			spec.ReplaceDeviceModel(from, to)
			out, err := json.Marshal(spec)
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.ReplaceAll(string(raw), from.String(), to.String()); string(out) != want {
				t.Errorf("spec = %s, want %s", out, want)
			}
		})
	}
}
