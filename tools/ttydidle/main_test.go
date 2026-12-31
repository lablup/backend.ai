package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// terminalServer pings the client until an input comes, then prints the answer. With drop it closes
// the connection after the first message.
func terminalServer(t *testing.T, drop bool) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{Subprotocols: []string{"tty"}}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		if _, _, err := conn.ReadMessage(); err != nil || drop {
			return
		}
		done := make(chan struct{})
		defer close(done)
		go func() {
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-done:
					return
				case <-tick.C:
					_ = conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second))
				}
			}
		}()
		for {
			_, message, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if string(message) == string(inputType)+input {
				_ = conn.WriteMessage(websocket.BinaryMessage, []byte(string(outputType)+answer))
			}
		}
	}))
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

func TestInputAfterTheIdleTimeGetsItsAnswer(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for real time")
	}
	if err := run(t.Context(), options{url: terminalServer(t, false), idle: 50 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
}

func TestClosedConnectionFails(t *testing.T) {
	err := run(t.Context(), options{url: terminalServer(t, true), idle: 50 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "with no input") {
		t.Fatalf("got %v, want a failure with no input", err)
	}
}
