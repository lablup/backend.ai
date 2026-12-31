package webhook

import (
	"fmt"
	"net/netip"
	"net/url"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Name is the kind.
const Name entityext.Name = "webhook"

// The limits of the timeout of a call.
const (
	DefaultTimeout = 10 * time.Second
	// MaxTimeout is the longest timeout an instance sets: the HTTP client of the assembly ends a
	// call after 30 seconds whatever the setting says.
	MaxTimeout = 30 * time.Second
)

// Settings is the `settings` of an instance of the kind webhook.
type Settings struct {
	URL           string `json:"url" description:"address the credential is sent to: https, or http for a loopback host"`
	Timeout       string `json:"timeout,omitempty" description:"time a call may take, a duration up to 30s such as 10s" default:"10s"`
	EmailVerified bool   `json:"email_verified,omitempty" description:"take the email the server gives as verified, which lets the instance link by email (trusted_email_link) and lets a user it creates accept and reject a share offered to that email; while off, a user it creates can do neither" default:"false"`
	UsernameLabel string `json:"username_label,omitempty" description:"label of the name input"`
	PasswordLabel string `json:"password_label,omitempty" description:"label of the password input"`
}

// Secret is the `secret` of an instance of the kind webhook.
type Secret struct {
	SigningSecret string `json:"signing_secret" description:"key of the HMAC-SHA256 signature of the request body"`
}

func (s Settings) timeout() (time.Duration, error) {
	if s.Timeout == "" {
		return DefaultTimeout, nil
	}
	d, err := time.ParseDuration(s.Timeout)
	if err != nil || d <= 0 || d > MaxTimeout {
		return 0, fmt.Errorf("timeout must be a duration up to %s", MaxTimeout)
	}
	return d, nil
}

// checkURL accepts an https address, and an http address only for a loopback host (the local
// stub): the credential and the signature are not sent in the clear to another host.
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("url must be an https address with a host and no user")
	}
	if u.Scheme == "http" && !loopback(u.Hostname()) {
		return fmt.Errorf("url must be https; http is allowed for a loopback host only")
	}
	return nil
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

func settingsRules(s Settings) entityext.FieldErrors {
	var errs entityext.FieldErrors
	if err := checkURL(s.URL); err != nil {
		errs = append(errs, entityext.FieldError{Path: "url", Rule: "invalid", Msg: err.Error()})
	}
	if _, err := s.timeout(); err != nil {
		errs = append(errs, entityext.FieldError{Path: "timeout", Rule: "invalid", Msg: err.Error()})
	}
	return errs
}

func secretRules(s Secret) entityext.FieldErrors {
	if s.SigningSecret == "" {
		return entityext.FieldErrors{{Path: "signing_secret", Rule: "invalid", Msg: "signing_secret is required"}}
	}
	return nil
}

// Provider is the kind webhook.
type Provider struct{}

// Descriptor declares the kind webhook. It provides no claim.
func (Provider) Descriptor() authplugin.Descriptor {
	settings, err := entityext.NewShape(settingsRules)
	if err != nil {
		// The shape is a fixed struct: a failure here is a programming error.
		panic(fmt.Errorf("webhook settings shape: %w", err))
	}
	secret, err := entityext.NewShape(secretRules)
	if err != nil {
		panic(fmt.Errorf("webhook secret shape: %w", err))
	}
	return authplugin.Descriptor{Name: Name, Settings: settings, Secret: secret}
}
