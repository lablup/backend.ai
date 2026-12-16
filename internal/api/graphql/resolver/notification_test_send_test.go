package resolver

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

type channelTester struct {
	id      entity.NotificationChannelID
	message string
}

func (c *channelTester) TestChannel(_ context.Context, id entity.NotificationChannelID, message string) error {
	c.id, c.message = id, message
	return nil
}

type ruleTester struct {
	id   entity.NotificationRuleID
	data map[string]string
}

func (r *ruleTester) TestRule(_ context.Context, id entity.NotificationRuleID, data map[string]string) (string, error) {
	r.id, r.data = id, data
	return "rendered", nil
}

func TestTestNotificationChannelMutation(t *testing.T) {
	tester := &channelTester{}
	res := &Resolver{}
	res.UseNotificationChannelTester(tester)
	id := uuid.Must(uuid.NewV7())
	got, err := res.Mutation().TestNotificationChannel(t.Context(), id, gen.TestNotificationChannelInput{Message: "hello"})
	if err != nil || got.EntityID != id {
		t.Fatalf("TestNotificationChannel() = %+v, %v, want the channel id", got, err)
	}
	if tester.id.UUID() != id || tester.message != "hello" {
		t.Errorf("tester got %v %q", tester.id, tester.message)
	}
}

func TestTestNotificationRuleMutation(t *testing.T) {
	tester := &ruleTester{}
	res := &Resolver{}
	res.UseNotificationRuleTester(tester)
	id := uuid.Must(uuid.NewV7())
	got, err := res.Mutation().TestNotificationRule(t.Context(), id, gen.TestNotificationRuleInput{Data: map[string]any{"status": "running"}})
	if err != nil || got.Message != "rendered" || tester.data["status"] != "running" || tester.id.UUID() != id {
		t.Fatalf("TestNotificationRule() = %+v, %v, tester %+v", got, err, tester)
	}
	_, err = res.Mutation().TestNotificationRule(t.Context(), id, gen.TestNotificationRuleInput{Data: "text"})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("data that is not an object: error = %v, want invalid input", err)
	}
}
