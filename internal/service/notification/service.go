package notificationservice

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
)

// ChannelStore is what the service asks the database about channels. The store of the
// notification channel implements it.
type ChannelStore interface {
	// TestTarget decides the send of a test message through the channel (the UPDATE of the
	// channel), records it in the audit log and returns where it goes.
	TestTarget(ctx context.Context, id entity.NotificationChannelID) (notificationdispatch.Channel, error)
	// SendTarget decides the use of the channel by the test message of a rule (the READ of the
	// channel) and returns where it goes. It records no audit entry.
	SendTarget(ctx context.Context, id entity.NotificationChannelID) (notificationdispatch.Channel, error)
}

// RuleStore is what the service asks the database about rules. The store of the notification
// rule implements it.
type RuleStore interface {
	// Get reads the rule (the READ of the rule). It records no audit entry.
	Get(ctx context.Context, id entity.NotificationRuleID) (notificationrule.Rule, error)
	// TestTarget decides the send of a test message of the rule (the UPDATE of the rule),
	// records it in the audit log and returns the rule.
	TestTarget(ctx context.Context, id entity.NotificationRuleID) (notificationrule.Rule, error)
}

// Deps are the objects the service calls.
type Deps struct {
	Channels ChannelStore
	Rules    RuleStore
	// Sender sends the test messages.
	Sender Sender
	// Renderer makes the message of a rule. Nil is notificationdispatch.NewRenderer.
	Renderer notificationdispatch.Renderer
	// Now is the clock of the timestamp of a rule message. Nil is time.Now.
	Now func() time.Time
}

// DefaultTestTimeout is the longest a test message takes to send when Options leaves it out.
const DefaultTestTimeout = 30 * time.Second

// Options tune the service. A zero field takes the default.
type Options struct {
	// TestTimeout is the longest the send of a test message takes, whatever the settings of the
	// channel say. The worker has no such limit.
	TestTimeout time.Duration
}

// Service runs the test messages of the channels and the rules. Build it with New.
type Service struct {
	channels ChannelStore
	rules    RuleStore
	sender   Sender
	renderer notificationdispatch.Renderer
	now      func() time.Time
	timeout  time.Duration
}

// New returns the Service.
func New(d Deps, opts Options) (*Service, error) {
	switch {
	case d.Channels == nil:
		return nil, errors.New("notification service: Channels is required")
	case d.Rules == nil:
		return nil, errors.New("notification service: Rules is required")
	case d.Sender == nil:
		return nil, errors.New("notification service: Sender is required")
	}
	if opts.TestTimeout < 0 {
		return nil, errors.New("notification service: TestTimeout must not be negative")
	}
	s := &Service{channels: d.Channels, rules: d.Rules, sender: d.Sender, renderer: d.Renderer, now: d.Now, timeout: opts.TestTimeout}
	if s.timeout == 0 {
		s.timeout = DefaultTestTimeout
	}
	if s.renderer == nil {
		s.renderer = notificationdispatch.NewRenderer()
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s, nil
}

// TestChannel sends message as it is through the channel. A channel that does not accept it is
// invalid input with the reason.
func (s *Service) TestChannel(ctx context.Context, id entity.NotificationChannelID, message string) error {
	channel, err := s.channels.TestTarget(ctx, id)
	if err != nil {
		return err
	}
	return s.send(ctx, errcode.Update, channel, message)
}

// TestRule renders the message template of the rule with data, sends the message through the
// channel of the rule and returns it. data holds the values the template reads as `.Data`. The
// READ of the channel is decided before the UPDATE of the rule, which records the audit entry.
// A template that does not render with data and a channel that does not accept the message are
// invalid input with the reason.
func (s *Service) TestRule(ctx context.Context, id entity.NotificationRuleID, data map[string]string) (string, error) {
	named, err := s.rules.Get(ctx, id)
	if err != nil {
		return "", err
	}
	channel, err := s.channels.SendTarget(ctx, named.ChannelID)
	if err != nil {
		return "", err
	}
	rule, err := s.rules.TestTarget(ctx, id)
	if err != nil {
		return "", err
	}
	vars := notificationdispatch.Vars{RuleType: rule.RuleType, Timestamp: s.now().UTC().Format(time.RFC3339), Data: data}
	body, err := s.renderer.Render(rule.MessageTemplate, vars)
	if err != nil {
		return "", notificationrule.Invalid(errcode.Update, "message_template does not render with data: "+err.Error())
	}
	if err := s.send(ctx, errcode.Update, channel, body); err != nil {
		return "", err
	}
	return body, nil
}

func (s *Service) send(ctx context.Context, op errcode.Operation, channel notificationdispatch.Channel, body string) error {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	id, err := uuid.NewV7()
	if err != nil {
		return errcode.NewEntity(notificationchannel.Type(), op, errcode.Internal).Wrap(err)
	}
	if err := s.sender.Send(ctx, notificationdispatch.Message{HistoryID: id, Channel: channel, Body: body}); err != nil {
		return notificationchannel.Invalid(op, "the channel did not accept the message: "+err.Error())
	}
	return nil
}
