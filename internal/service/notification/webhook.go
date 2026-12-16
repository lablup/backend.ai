package notificationservice

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
)

// The headers a webhook request carries besides the ones of the channel.
const (
	// HistoryIDHeader holds the id of the history row of the delivery, so a receiver can drop a
	// delivery it got twice.
	HistoryIDHeader = "X-Notification-History-Id"
	// SignatureHeader holds `sha256=` and the hex HMAC-SHA256 of the body under the signing key.
	SignatureHeader = "X-Signature-256"
)

const (
	webhookType        = "webhook"
	defaultContentType = "application/json"
	defaultTimeout     = 30 * time.Second
	failureBodyLimit   = 1024
	discardLimit       = 64 * 1024
)

// webhookSettings is the `settings` of a webhook channel.
type webhookSettings struct {
	URL                string            `json:"url"`
	ContentType        string            `json:"content_type"`
	Headers            map[string]string `json:"headers"`
	TimeoutSeconds     int               `json:"timeout_seconds"`
	SuccessStatusCodes []int             `json:"success_status_codes"`
}

// webhookSecret is the `secret` of a webhook channel.
type webhookSecret struct {
	SigningKey string            `json:"signing_key"`
	Headers    map[string]string `json:"headers"`
}

// Webhook sends a message as the body of a POST to the url of a webhook channel. It does not
// follow a redirect and reads only the start of the response. Build it with NewWebhook.
type Webhook struct {
	client     *http.Client
	statusOnly bool
}

// NewWebhook returns a Webhook that sends with client. A nil client is a client that does not
// follow a redirect.
func NewWebhook(client *http.Client) *Webhook {
	if client == nil {
		client = &http.Client{}
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Webhook{client: &c}
}

// StatusOnly returns a Webhook that answers a failed request with the status code only, not the
// start of the response body. The API server uses it for a test message, so a caller cannot
// read the answer of an address the server can reach.
func (w *Webhook) StatusOnly() *Webhook {
	c := *w
	c.statusOnly = true
	return &c
}

// Types is the webhook channel type.
func (*Webhook) Types() []string { return []string{webhookType} }

// Send posts the message. The error never holds the url or a header value of the channel.
func (w *Webhook) Send(ctx context.Context, m notificationdispatch.Message) error {
	settings, err := entityext.DecodeSettings[webhookSettings](m.Channel.Settings)
	if err != nil {
		return errors.New("the webhook settings do not decode")
	}
	var secret webhookSecret
	if m.Channel.Secret != "" {
		if err := json.Unmarshal([]byte(m.Channel.Secret), &secret); err != nil {
			return errors.New("the webhook secret does not decode")
		}
	}
	u, err := url.Parse(settings.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("the webhook url is not an http or https url")
	}
	timeout := defaultTimeout
	if settings.TimeoutSeconds > 0 {
		timeout = time.Duration(settings.TimeoutSeconds) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body := []byte(m.Body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return errors.New("the webhook request cannot be built")
	}
	for k, v := range settings.Headers {
		req.Header.Set(k, v)
	}
	for k, v := range secret.Headers {
		req.Header.Set(k, v)
	}
	contentType := settings.ContentType
	if contentType == "" {
		contentType = defaultContentType
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set(HistoryIDHeader, m.HistoryID.String())
	if secret.SigningKey != "" {
		mac := hmac.New(sha256.New, []byte(secret.SigningKey))
		mac.Write(body)
		req.Header.Set(SignatureHeader, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := w.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("the webhook request timed out or was cancelled")
		}
		return errors.New("the webhook request failed to connect")
	}
	defer func() { _ = resp.Body.Close() }()
	if slices.Contains(successCodes(settings), resp.StatusCode) {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, discardLimit))
		return nil
	}
	if w.statusOnly {
		return fmt.Errorf("the webhook answered %d", resp.StatusCode)
	}
	head, _ := io.ReadAll(io.LimitReader(resp.Body, failureBodyLimit))
	return fmt.Errorf("the webhook answered %d: %s", resp.StatusCode, storable(string(head)))
}

// storable returns s as text a text column keeps: invalid UTF-8 is dropped and so is NUL.
func storable(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
}

func successCodes(s webhookSettings) []int {
	if len(s.SuccessStatusCodes) > 0 {
		return s.SuccessStatusCodes
	}
	return []int{http.StatusOK, http.StatusCreated, http.StatusAccepted, http.StatusNoContent}
}
