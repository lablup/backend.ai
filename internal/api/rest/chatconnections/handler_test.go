package chatconnectionsrest

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/chatconnectionapi"
	"github.com/lablup/backend.ai/internal/api/rest/chatconnections/gen"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
)

// captureOps records the input of Create.
type captureOps struct {
	chatconnectionapi.Ops
	created chatconnection.CreateInput
	updated chatconnection.UpdateInput
}

func (c *captureOps) Create(_ context.Context, in chatconnection.CreateInput) (chatconnection.ChatConnection, error) {
	c.created = in
	return chatconnection.ChatConnection{Name: in.Name, BaseURL: in.BaseURL, HasAPIKey: in.APIKey != nil}, nil
}

func TestCreateMyTakesTheKeyAndAnswersHasAPIKeyOnly(t *testing.T) {
	ops := &captureOps{}
	key := "HIDDEN-KEY"
	res, err := (&Handler{ops: ops}).CreateMyChatConnection(t.Context(), gen.CreateMyChatConnectionRequestObject{
		Body: &gen.CreateMyChatConnectionInput{Name: "n", BaseUrl: "https://h.example.com", ApiKey: &key},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ops.created.APIKey == nil || string(*ops.created.APIKey) != key {
		t.Fatalf("Create got no key")
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if out := string(raw); !strings.Contains(out, `"has_api_key":true`) || strings.Contains(out, key) || strings.Contains(out, `"api_key"`) {
		t.Fatalf("response = %s", out)
	}
}
