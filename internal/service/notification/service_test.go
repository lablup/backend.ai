package notificationservice_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	notificationservice "github.com/lablup/backend.ai/internal/service/notification"
)

type fakeChannels struct {
	channel    notificationdispatch.Channel
	testErr    error
	sendErr    error
	testCalls  int
	sendCalled entity.NotificationChannelID
}

func (f *fakeChannels) TestTarget(context.Context, entity.NotificationChannelID) (notificationdispatch.Channel, error) {
	f.testCalls++
	return f.channel, f.testErr
}

func (f *fakeChannels) SendTarget(_ context.Context, id entity.NotificationChannelID) (notificationdispatch.Channel, error) {
	f.sendCalled = id
	return f.channel, f.sendErr
}

type fakeRules struct {
	rule    notificationrule.Rule
	err     error
	getErr  error
	audited bool
}

func (f *fakeRules) Get(context.Context, entity.NotificationRuleID) (notificationrule.Rule, error) {
	return f.rule, f.getErr
}

func (f *fakeRules) TestTarget(context.Context, entity.NotificationRuleID) (notificationrule.Rule, error) {
	f.audited = true
	return f.rule, f.err
}

type recordingSender struct {
	sent []notificationdispatch.Message
	err  error
}

func (*recordingSender) Types() []string { return []string{"webhook"} }

func (s *recordingSender) Send(_ context.Context, m notificationdispatch.Message) error {
	s.sent = append(s.sent, m)
	return s.err
}

type serviceEnv struct {
	channels *fakeChannels
	rules    *fakeRules
	sender   *recordingSender
	service  *notificationservice.Service
}

func newServiceEnv(t *testing.T) serviceEnv {
	t.Helper()
	channelID := entity.NewID[entity.NotificationChannelKind](uuid.Must(uuid.NewV7()))
	e := serviceEnv{
		channels: &fakeChannels{channel: notificationdispatch.Channel{Type: "webhook", Secret: `{"signing_key":"k"}`}},
		rules: &fakeRules{rule: notificationrule.Rule{
			RuleType: "session.terminated", ChannelID: channelID,
			MessageTemplate: "{{ .RuleType }} {{ .Data.session_name }} at {{ .Timestamp }}",
		}},
		sender: &recordingSender{},
	}
	s, err := notificationservice.New(notificationservice.Deps{
		Channels: e.channels, Rules: e.rules, Sender: e.sender,
		Now: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
	}, notificationservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e.service = s
	return e
}

func channelID() entity.NotificationChannelID {
	return entity.NewID[entity.NotificationChannelKind](uuid.Must(uuid.NewV7()))
}

func ruleID() entity.NotificationRuleID {
	return entity.NewID[entity.NotificationRuleKind](uuid.Must(uuid.NewV7()))
}

// The message goes to the channel as it is, with the channel the store decided on.
func TestTestChannelSendsTheMessage(t *testing.T) {
	e := newServiceEnv(t)
	if err := e.service.TestChannel(t.Context(), channelID(), "hello"); err != nil {
		t.Fatal(err)
	}
	if len(e.sender.sent) != 1 || e.sender.sent[0].Body != "hello" || e.sender.sent[0].Channel.Type != e.channels.channel.Type || e.sender.sent[0].Channel.Secret != e.channels.channel.Secret {
		t.Errorf("sent = %+v, want hello to the channel of the store", e.sender.sent)
	}
	if e.sender.sent[0].HistoryID == uuid.Nil {
		t.Error("the message has no id for the webhook header")
	}
}

// A refused decision sends nothing and keeps its error; a channel that does not accept the
// message is invalid input with the reason.
func TestTestChannelFailures(t *testing.T) {
	e := newServiceEnv(t)
	e.channels.testErr = errcode.NewEntity(entity.NotificationChannelKind{}.Type(), errcode.Update, errcode.Forbidden)
	if err := e.service.TestChannel(t.Context(), channelID(), "hello"); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("TestChannel() error = %v, want forbidden", err)
	}
	if len(e.sender.sent) != 0 {
		t.Errorf("sent = %+v, want nothing", e.sender.sent)
	}
	e = newServiceEnv(t)
	e.sender.err = errors.New("the webhook answered 500: no")
	err := e.service.TestChannel(t.Context(), channelID(), "hello")
	if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "answered 500") {
		t.Errorf("TestChannel() error = %v, want invalid input with the reason", err)
	}
}

// The template is filled with the data, the rule type and the time, and the message that is
// sent is the one that is returned.
func TestTestRuleRendersAndSends(t *testing.T) {
	e := newServiceEnv(t)
	got, err := e.service.TestRule(t.Context(), ruleID(), map[string]string{"session_name": "train"})
	if err != nil {
		t.Fatal(err)
	}
	want := "session.terminated train at 2026-01-02T03:04:05Z"
	if got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	if len(e.sender.sent) != 1 || e.sender.sent[0].Body != want || e.sender.sent[0].Channel.Type != e.channels.channel.Type || e.sender.sent[0].Channel.Secret != e.channels.channel.Secret {
		t.Errorf("sent = %+v, want the message to the channel of the rule", e.sender.sent)
	}
	if e.channels.sendCalled != e.rules.rule.ChannelID {
		t.Errorf("channel read = %v, want the channel of the rule %v", e.channels.sendCalled, e.rules.rule.ChannelID)
	}
}

func TestTestRuleFailures(t *testing.T) {
	forbidden := errcode.NewEntity(entity.NotificationRuleKind{}.Type(), errcode.Update, errcode.Forbidden)
	for _, tt := range []struct {
		name  string
		setup func(serviceEnv)
		data  map[string]string
		want  error
		text  string
	}{
		{"rule refused", func(e serviceEnv) { e.rules.err = forbidden }, map[string]string{"session_name": "x"}, errcode.Forbidden, ""},
		{"channel refused", func(e serviceEnv) { e.channels.sendErr = forbidden }, map[string]string{"session_name": "x"}, errcode.Forbidden, ""},
		{"rule not readable", func(e serviceEnv) { e.rules.getErr = forbidden }, map[string]string{"session_name": "x"}, errcode.Forbidden, ""},
		{"template needs a value", func(serviceEnv) {}, map[string]string{}, errcode.InvalidInput, "does not render"},
		{"send fails", func(e serviceEnv) { e.sender.err = errors.New("down") }, map[string]string{"session_name": "x"}, errcode.InvalidInput, "down"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newServiceEnv(t)
			tt.setup(e)
			_, err := e.service.TestRule(t.Context(), ruleID(), tt.data)
			if !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.text) {
				t.Fatalf("TestRule() error = %v, want %v containing %q", err, tt.want, tt.text)
			}
			if tt.name != "send fails" && len(e.sender.sent) != 0 {
				t.Errorf("sent = %+v, want nothing", e.sender.sent)
			}
			if tt.name == "channel refused" && e.rules.audited {
				t.Error("the rule decided its UPDATE and audit entry after the channel was refused")
			}
		})
	}
}

func TestNewNeedsItsObjects(t *testing.T) {
	e := newServiceEnv(t)
	for name, d := range map[string]notificationservice.Deps{
		"channels": {Rules: e.rules, Sender: e.sender},
		"rules":    {Channels: e.channels, Sender: e.sender},
		"sender":   {Channels: e.channels, Rules: e.rules},
	} {
		if _, err := notificationservice.New(d, notificationservice.Options{}); err == nil {
			t.Errorf("New() without %s: error = nil", name)
		}
	}
}

// The router sends with the sender of the channel type and fails for a type with none.
func TestRouter(t *testing.T) {
	hook := &recordingSender{}
	r := notificationservice.NewRouter(hook, notificationservice.NewEmail(notificationservice.EmailOptions{}))
	if got := strings.Join(r.Types(), ","); got != "webhook,email" {
		t.Errorf("Types() = %q, want webhook,email", got)
	}
	m := notificationdispatch.Message{Channel: notificationdispatch.Channel{Type: "webhook"}, Body: "x"}
	if err := r.Send(t.Context(), m); err != nil || len(hook.sent) != 1 {
		t.Errorf("Send() = %v, sent %d, want the webhook sender to get it", err, len(hook.sent))
	}
	m.Channel.Type = "slack"
	if err := r.Send(t.Context(), m); err == nil {
		t.Error("Send() to a type with no sender: error = nil")
	}
}

// The test message of a channel arrives at a webhook receiver and at an SMTP server, each
// through the sender of the type of its channel.
func TestTestChannelThroughTheRealSenders(t *testing.T) {
	var gotBody string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hook.Close()
	smtpSrv := newSMTPServer(t, nil)

	e := newServiceEnv(t)
	webhookSettings := mustSettings(t, `{"url":"`+hook.URL+`"}`)
	e.channels.channel = notificationdispatch.Channel{Type: "webhook", Settings: webhookSettings}
	s, err := notificationservice.New(notificationservice.Deps{
		Channels: e.channels, Rules: e.rules,
		Sender: notificationservice.NewRouter(notificationservice.NewWebhook(nil), notificationservice.NewEmail(notificationservice.EmailOptions{})),
	}, notificationservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.TestChannel(t.Context(), channelID(), "test message"); err != nil {
		t.Fatal(err)
	}
	if gotBody != "test message" {
		t.Errorf("webhook body = %q, want the test message", gotBody)
	}

	e.channels.channel = emailMessage(t, plainSettings(smtpSrv.port()), "", "").Channel
	if err := s.TestChannel(t.Context(), channelID(), "test message"); err != nil {
		t.Fatal(err)
	}
	got := smtpSrv.wait(t)
	msg := got.parse(t)
	if msg.subject != "test message" || strings.TrimSpace(msg.body) != "test message" || len(got.To) != 2 {
		t.Errorf("mail = subject %q, body %q, to %v, want the test message to both recipients", msg.subject, msg.body, got.To)
	}
}

func mustSettings(t *testing.T, raw string) entityext.Settings {
	t.Helper()
	s, err := entityext.NewSettings([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A test message ends at the timeout of the options, whatever the sender would take.
func TestTestChannelEndsAtTheTimeout(t *testing.T) {
	e := newServiceEnv(t)
	slow := &blockingSender{}
	s, err := notificationservice.New(notificationservice.Deps{Channels: e.channels, Rules: e.rules, Sender: slow}, notificationservice.Options{TestTimeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.TestChannel(t.Context(), channelID(), "x"); err == nil || !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("TestChannel() error = %v, want invalid input after the timeout", err)
	}
	if !slow.ended {
		t.Error("the sender was not stopped")
	}
}

type blockingSender struct{ ended bool }

func (*blockingSender) Types() []string { return []string{"webhook"} }

func (b *blockingSender) Send(ctx context.Context, _ notificationdispatch.Message) error {
	<-ctx.Done()
	b.ended = true
	return ctx.Err()
}

// A webhook that answers with a failure gives its status code and no body to the API server.
func TestTestChannelDoesNotReturnTheWebhookBody(t *testing.T) {
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "internal-secret-body", http.StatusInternalServerError)
	}))
	defer hook.Close()
	e := newServiceEnv(t)
	e.channels.channel = notificationdispatch.Channel{Type: "webhook", Settings: mustSettings(t, `{"url":"`+hook.URL+`"}`)}
	s, err := notificationservice.New(notificationservice.Deps{
		Channels: e.channels, Rules: e.rules, Sender: notificationservice.NewWebhook(nil).StatusOnly(),
	}, notificationservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = s.TestChannel(t.Context(), channelID(), "x")
	if err == nil || !strings.Contains(err.Error(), "answered 500") || strings.Contains(err.Error(), "internal-secret-body") {
		t.Errorf("TestChannel() error = %v, want the status and not the body", err)
	}
}
