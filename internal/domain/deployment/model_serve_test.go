package deployment_test

import (
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

// A revision a new model revision could not be made of is served with its ports alone.
func TestServeOfADefinitionServeModelRefusesHoldsItsPortsAlone(t *testing.T) {
	layers := []deployment.DefinitionLayer{{Raw: json.RawMessage(`{"models":[{"service":{"port":8000,"start_command":"serve ${{ x }}"}}]}`)}}
	got, err := deployment.PortlessRevision{}.Serve(layers)
	if err != nil {
		t.Fatal(err)
	}
	if got.Refused == nil || got.Model != nil || len(got.Ports) != 1 || got.Ports[0].Port != 8000 {
		t.Fatalf("serving = %+v", got)
	}
}
