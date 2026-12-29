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

// A refused revision main made keeps a health check with max_retries 0, read as 1.
func TestServeOfARefusedDefinitionReadsNoRetriesAsOne(t *testing.T) {
	layers := []deployment.DefinitionLayer{{Raw: json.RawMessage(`{"models":[{"model_path":"/models","service":{"port":8000,
		"pre_start_actions":[{"action":"write_tempfile","args":{"content":"x"}}],"health_check":{"enable":true,"path":"/h","max_retries":0}}}]}`)}}
	got, err := deployment.PortlessRevision{}.Serve(layers)
	if err != nil {
		t.Fatal(err)
	}
	if got.Refused == nil || got.HealthCheck == nil || got.HealthCheck.MaxRetries != 1 {
		t.Fatalf("serving = %+v", got)
	}
}

// main gave every model of a definition the path of the last one as BACKEND_MODEL_PATH.
func TestServeGivesTheModelPathOfTheLastModel(t *testing.T) {
	layers := []deployment.DefinitionLayer{{Raw: json.RawMessage(`{"models":[
		{"model_path":"/models/a","service":{"port":8000,"start_command":"serve"}},
		{"model_path":"/models/b","service":{"port":8001,"start_command":"serve"}}]}`)}}
	got, err := deployment.PortlessRevision{}.Serve(layers)
	if err != nil {
		t.Fatal(err)
	}
	var environ map[string]string
	if got.Model == nil {
		t.Fatalf("serving = %+v", got)
	}
	if err := json.Unmarshal(got.Model.Environ, &environ); err != nil {
		t.Fatal(err)
	}
	if environ["BACKEND_MODEL_PATH"] != "/models/b" {
		t.Errorf("BACKEND_MODEL_PATH = %q", environ["BACKEND_MODEL_PATH"])
	}
}
