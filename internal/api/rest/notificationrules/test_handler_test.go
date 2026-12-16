package notificationrulesrest

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/notificationrules/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

type recordingTester struct {
	id   entity.NotificationRuleID
	data map[string]string
}

func (r *recordingTester) TestRule(_ context.Context, id entity.NotificationRuleID, data map[string]string) (string, error) {
	r.id, r.data = id, data
	return "rendered", nil
}

// The handler passes the id and the string data to the tester and answers the message.
func TestTestNotificationRule(t *testing.T) {
	tester := &recordingTester{}
	h := &Handler{tester: tester}
	id := uuid.Must(uuid.NewV7())
	res, err := h.TestNotificationRule(t.Context(), gen.TestNotificationRuleRequestObject{
		NotificationRuleId: id, Body: &gen.TestNotificationRuleInput{Data: map[string]any{"session_name": "train"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ok, is := res.(gen.TestNotificationRule200JSONResponse); !is || ok.Message != "rendered" {
		t.Errorf("response = %#v, want 200 with the message", res)
	}
	if tester.id.UUID() != id || tester.data["session_name"] != "train" {
		t.Errorf("tester got %v %v, want the rule and the data", tester.id, tester.data)
	}
}

// Data that is not an object of strings is invalid input and reaches no tester.
func TestTestNotificationRuleRefusesBadData(t *testing.T) {
	tester := &recordingTester{}
	h := &Handler{tester: tester}
	_, err := h.TestNotificationRule(t.Context(), gen.TestNotificationRuleRequestObject{
		NotificationRuleId: uuid.Must(uuid.NewV7()), Body: &gen.TestNotificationRuleInput{Data: []any{"x"}},
	})
	if !errors.Is(err, errcode.InvalidInput) || tester.data != nil {
		t.Errorf("error = %v, tester data = %v, want invalid input and no call", err, tester.data)
	}
}
