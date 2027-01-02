//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// The worker collects and sends every 10 seconds.
	deliveryTimeout = 2 * time.Minute
	// deliverySettle covers two more passes of the worker, which would send a duplicate.
	deliverySettle = 25 * time.Second
	// deliveryPageLimit holds the deliveries of the sessions that ended meanwhile, newest first.
	deliveryPageLimit = 100

	deliverySucceeded = "succeeded"
	deliveryFailed    = "failed"

	notificationTemplate = "it-notify session={{ .Data.session_name }} status={{ .Data.status }}"
)

// webhookReceiver is a server on 127.0.0.1 that keeps the bodies posted to it. The worker has to
// run on the host of the test to reach it.
type webhookReceiver struct {
	url string

	mu     sync.Mutex
	bodies []string
}

func newWebhookReceiver(t *testing.T) *webhookReceiver {
	t.Helper()
	r := &webhookReceiver{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.bodies = append(r.bodies, string(body))
	}))
	t.Cleanup(server.Close)
	r.url = server.URL
	return r
}

// containing returns the received bodies that contain part.
func (r *webhookReceiver) containing(part string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(r.bodies), func(body string) bool { return !strings.Contains(body, part) })
}

// delivery is a delivery as both protocols answer it. The status is in lower case.
type delivery struct {
	TargetID     string
	Status       string
	Attempts     int
	ErrorMessage string
}

// notificationAPI makes the notification calls of one phase with one protocol.
type notificationAPI struct {
	c        Caller
	protocol Protocol
}

// notificationKind is what tells the calls of the channels and of the rules apart.
type notificationKind struct {
	// path is the REST collection, idPath the path of one item.
	path, idPath string
	createField  string
	createInput  string
}

// notificationSpec is a channel or a rule to create. input holds the REST names of the fields,
// with a name.
type notificationSpec struct {
	kind  notificationKind
	input map[string]any
}

func channelKind() notificationKind {
	return notificationKind{
		path: "/v2/notification-channels", idPath: "/v2/notification-channels/{notification_channel_id}",
		createField: "adminCreateNotificationChannel", createInput: "CreateNotificationChannelInput",
	}
}

func ruleKind() notificationKind {
	return notificationKind{
		path: "/v2/notification-rules", idPath: "/v2/notification-rules/{notification_rule_id}",
		createField: "adminCreateNotificationRule", createInput: "CreateNotificationRuleInput",
	}
}

func TestNotificationDeliver(t *testing.T) {
	runSessionScenario(t, "notification.deliver", func(t *testing.T, s *Scenario, protocol Protocol) {
		// Made first, so that it closes after the rule is purged.
		receiver := newWebhookReceiver(t)
		setup := sessionAPI{c: s.Call(PhaseSetup), protocol: ProtocolREST}
		name := s.Name("it-notify-ses")
		sessionID := createSession(t, s, setup, sessionSpec{name: name, sessionType: sessionTypeInteractive})
		awaitRunningSession(t, setup, sessionID)

		api := notificationAPI{c: s.Call(PhaseScenario), protocol: protocol}
		channelName := s.Name("it-notify-channel")
		channelID := createNotification(t, s, api, notificationSpec{kind: channelKind(), input: map[string]any{
			"name": channelName, "type": "webhook", "settings": map[string]any{"url": receiver.url},
		}})
		ruleInput := map[string]any{
			"name": s.Name("it-notify-rule"), "rule_type": "session.terminated", "channel_id": channelID,
			"message_template": notificationTemplate,
		}
		ruleID := createNotification(t, s, api, notificationSpec{kind: ruleKind(), input: ruleInput})

		sessions := sessionAPI{c: s.Call(PhaseScenario), protocol: protocol}
		if err := sessions.terminate(t.Context(), sessionID); err != nil {
			t.Fatal(err)
		}
		ended, err := sessions.wait(t.Context(), sessionID, scenarioSession.ended)
		if err != nil {
			t.Fatal(err)
		}
		if ended.State != sessionTerminated {
			t.Fatalf("state = %q, want %q", ended.State, sessionTerminated)
		}

		marker, want := "session="+name+" ", "it-notify session="+name+" status=terminated"
		if err := api.waitSent(t.Context(), ruleID, sessionID); err != nil {
			t.Fatalf("%v; received of the session: %q", err, receiver.containing(marker))
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(deliverySettle):
		}
		if got := receiver.containing(marker); !slices.Equal(got, []string{want}) {
			t.Errorf("messages of the session = %q, want one %q", got, want)
		}
		got, err := api.deliveries(t.Context(), ruleID, sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Status != deliverySucceeded {
			t.Errorf("deliveries of the session = %+v, want one %q", got, deliverySucceeded)
		}
	})
}

// createNotification creates a channel or a rule that the cleanup purges.
func createNotification(t *testing.T, s *Scenario, api notificationAPI, spec notificationSpec) string {
	t.Helper()
	kind := spec.kind
	name, ok := spec.input["name"].(string)
	if !ok {
		t.Fatalf("input %v has no name", spec.input)
	}
	var id string
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		c := s.Call(PhaseCleanup)
		ids := []string{id}
		if id == "" {
			found, err := c.IDsByName(ctx, kind.path+"/search", name)
			if err != nil {
				return err
			}
			ids = found
		}
		for _, found := range ids {
			route := Route{Method: http.MethodPost, Path: kind.idPath + "/purge", Args: []string{found}}
			if err := c.REST(ctx, route, nil, nil); err != nil {
				return err
			}
		}
		return nil
	})
	id, err := api.create(t.Context(), kind, spec.input)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (a notificationAPI) create(ctx context.Context, kind notificationKind, in map[string]any) (string, error) {
	if a.protocol == ProtocolREST {
		var created struct {
			ID string `json:"id"`
		}
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: kind.path}, in, &created)
		return created.ID, err
	}
	// The GraphQL names of the keys that differ from the REST ones.
	names := map[string]string{"rule_type": "ruleType", "channel_id": "channelId", "message_template": "messageTemplate"}
	input := map[string]any{}
	for key, value := range in {
		if renamed, ok := names[key]; ok {
			key = renamed
		}
		input[key] = value
	}
	var created struct {
		EntityID string `json:"entityId"`
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     kind.createField,
		Query:     `mutation($input: ` + kind.createInput + `!) { ` + kind.createField + `(input: $input) { entityId } }`,
		Variables: map[string]any{"input": input},
	}, &created)
	return created.EntityID, err
}

// deliveries returns the deliveries of the rule for the target.
func (a notificationAPI) deliveries(ctx context.Context, ruleID, targetID string) ([]delivery, error) {
	var all []delivery
	if a.protocol == ProtocolREST {
		var page struct {
			Items []struct {
				TargetID     string `json:"target_id"`
				Status       string `json:"status"`
				Attempts     int    `json:"attempts"`
				ErrorMessage string `json:"error_message"`
			} `json:"items"`
		}
		route := Route{Method: http.MethodPost, Path: ruleKind().idPath + "/deliveries/search", Args: []string{ruleID}}
		if err := a.c.REST(ctx, route, map[string]any{"limit": deliveryPageLimit}, &page); err != nil {
			return nil, err
		}
		for _, d := range page.Items {
			all = append(all, delivery{TargetID: d.TargetID, Status: d.Status, Attempts: d.Attempts, ErrorMessage: d.ErrorMessage})
		}
	} else {
		var rule struct {
			Deliveries struct {
				Items []struct {
					TargetID     string `json:"targetId"`
					Status       string `json:"status"`
					Attempts     int    `json:"attempts"`
					ErrorMessage string `json:"errorMessage"`
				} `json:"items"`
			} `json:"deliveries"`
		}
		err := a.c.GraphQL(ctx, Operation{
			Field: "notificationRule",
			Query: `query($id: UUID!, $limit: Int) { notificationRule(id: $id) { ` +
				`deliveries(limit: $limit) { items { targetId status attempts errorMessage } } } }`,
			Variables: map[string]any{"id": ruleID, "limit": deliveryPageLimit},
		}, &rule)
		if err != nil {
			return nil, err
		}
		for _, d := range rule.Deliveries.Items {
			all = append(all, delivery{
				TargetID: d.TargetID, Status: strings.ToLower(d.Status), Attempts: d.Attempts, ErrorMessage: d.ErrorMessage,
			})
		}
	}
	return slices.DeleteFunc(all, func(d delivery) bool { return d.TargetID != targetID }), nil
}

// waitSent reads the deliveries until the one of the target succeeded, and tells what it saw last
// when it failed or the time is up.
func (a notificationAPI) waitSent(ctx context.Context, ruleID, targetID string) error {
	ctx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	defer cancel()
	var last []delivery
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := a.deliveries(ctx, ruleID, targetID)
		if err != nil {
			return false, err
		}
		last = got
		if slices.ContainsFunc(got, func(d delivery) bool { return d.Status == deliveryFailed }) {
			return false, errors.New("the delivery failed")
		}
		return slices.ContainsFunc(got, func(d delivery) bool { return d.Status == deliverySucceeded }), nil
	})
	if err != nil {
		return fmt.Errorf("rule %s, session %s, last deliveries %+v: %w", ruleID, targetID, last, err)
	}
	return nil
}
