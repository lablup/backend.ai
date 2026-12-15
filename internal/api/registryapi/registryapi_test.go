package registryapi_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestParseSettingsNamesTheOperationOfTheRequest(t *testing.T) {
	_, err := registryapi.ParseSettings(containerregistry.Type(), errcode.Create, []byte(`[]`))
	if err == nil {
		t.Fatal("settings that is not an object is invalid")
	}
	if code := err.(*errcode.Error).Code(); !strings.Contains(code, "create") || strings.Contains(code, "update") {
		t.Errorf("code = %q, want the create operation", code)
	}
	if _, body := problem.Of(err); body.Data == nil || len(body.Data.Errors) == 0 {
		t.Errorf("data.errors is lost: %+v", body.Data)
	}
	if _, err := registryapi.ParseSettings(containerregistry.Type(), errcode.Create, []byte(`{"a":"b"}`)); err != nil {
		t.Errorf("an object is valid: %v", err)
	}
}
