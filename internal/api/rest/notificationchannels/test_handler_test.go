package notificationchannelsrest

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/notificationchannels/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

type recordingTester struct {
	id      entity.NotificationChannelID
	message string
	err     error
}

func (r *recordingTester) TestChannel(_ context.Context, id entity.NotificationChannelID, message string) error {
	r.id, r.message = id, message
	return r.err
}

// The handler passes the id and the message to the tester and answers the id of the channel.
func TestTestNotificationChannel(t *testing.T) {
	tester := &recordingTester{}
	h := &Handler{tester: tester}
	id := uuid.Must(uuid.NewV7())
	res, err := h.TestNotificationChannel(t.Context(), gen.TestNotificationChannelRequestObject{
		NotificationChannelId: id, Body: &gen.TestNotificationChannelInput{Message: "hello"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ok, is := res.(gen.TestNotificationChannel200JSONResponse); !is || ok.Id != id {
		t.Errorf("response = %#v, want 200 with the channel id", res)
	}
	if tester.id.UUID() != id || tester.message != "hello" {
		t.Errorf("tester got %v %q, want the channel and the message", tester.id, tester.message)
	}
}

// A message the channel does not accept is the error of the tester.
func TestTestNotificationChannelFailure(t *testing.T) {
	want := errcode.NewEntity(entity.NotificationChannelKind{}.Type(), errcode.Update, errcode.InvalidInput)
	h := &Handler{tester: &recordingTester{err: want}}
	_, err := h.TestNotificationChannel(t.Context(), gen.TestNotificationChannelRequestObject{
		NotificationChannelId: uuid.Must(uuid.NewV7()), Body: &gen.TestNotificationChannelInput{Message: "m"},
	})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("error = %v, want invalid input", err)
	}
}
