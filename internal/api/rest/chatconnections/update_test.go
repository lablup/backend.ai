package chatconnectionsrest

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/chatconnections/gen"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
)

// Update records the input of Update.
func (c *captureOps) Update(_ context.Context, _ chatconnection.ID, in chatconnection.UpdateInput) (chatconnection.ChatConnection, error) {
	c.updated = in
	return chatconnection.ChatConnection{}, nil
}

func TestUpdateKeepsLeftOutNullAndSetApart(t *testing.T) {
	for _, c := range []struct {
		body               string
		omitted, null, set bool
		modelOmitted       bool
	}{
		{body: `{}`, omitted: true, modelOmitted: true},
		{body: `{"api_key":null,"model":null}`, null: true},
		{body: `{"api_key":"HIDDEN-KEY"}`, set: true, modelOmitted: true},
	} {
		var in gen.UpdateChatConnectionInput
		if err := json.Unmarshal([]byte(c.body), &in); err != nil {
			t.Fatal(err)
		}
		ops := &captureOps{}
		if _, err := (&Handler{ops: ops}).UpdateChatConnection(t.Context(), gen.UpdateChatConnectionRequestObject{Body: &in}); err != nil {
			t.Fatal(err)
		}
		got := ops.updated.APIKey
		if got.IsOmitted() != c.omitted || got.IsNull() != c.null || got.IsSet() != c.set || ops.updated.Model.IsOmitted() != c.modelOmitted {
			t.Errorf("%s: input = %+v", c.body, ops.updated)
		}
	}
}
