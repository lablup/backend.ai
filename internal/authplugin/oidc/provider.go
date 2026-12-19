package oidc

import (
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/oauthkit"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Kind is the name of the kind oidc.
const Kind entityext.Name = "oidc"

// providerSettings is the `settings` of an instance of the kind oidc.
type providerSettings struct {
	Issuer            string   `json:"issuer" description:"issuer identifier of the IdP; its discovery document is at <issuer>/.well-known/openid-configuration"`
	ClientID          string   `json:"client_id" description:"client id registered at the IdP"`
	Scopes            []string `json:"scopes,omitempty" description:"scopes to ask; must hold openid (default openid, profile, email)"`
	ResponseMode      string   `json:"response_mode,omitempty" enum:"query,form_post" default:"query" description:"how the IdP returns the authorization response: in the query (GET callback) or as a form (POST callback)"`
	UsernameClaim     string   `json:"username_claim,omitempty" default:"preferred_username" description:"claim of the ID token the username comes from"`
	AllowInsecureHTTP bool     `json:"allow_insecure_http,omitempty" default:"false" description:"accept http addresses for the issuer and its endpoints; for an IdP of a local setup only"`
}

// providerSecret is the `secret` of an instance of the kind oidc.
type providerSecret struct {
	ClientSecret string `json:"client_secret,omitempty" description:"client secret registered at the IdP; leave it out for a public client"`
}

func rules(s providerSettings) entityext.FieldErrors {
	errs := oauthkit.EndpointRule("issuer", s.Issuer, s.AllowInsecureHTTP)
	if s.ClientID == "" {
		errs = append(errs, entityext.FieldError{Path: "client_id", Rule: "required", Msg: "must not be empty"})
	}
	if s.Scopes != nil && !slices.Contains(s.Scopes, "openid") {
		errs = append(errs, entityext.FieldError{Path: "scopes", Rule: "invalid", Msg: "must hold openid"})
	}
	return errs
}

// Provider is the kind oidc.
type Provider struct{}

// Descriptor declares the kind oidc.
func (Provider) Descriptor() authplugin.Descriptor {
	return oauthkit.DescriptorOf[providerSettings, providerSecret](Kind, rules)
}

// Configure makes the method of the instance. It opens no connection.
func (Provider) Configure(env authplugin.Env, cfg authplugin.Config) (authplugin.Method, error) {
	s, err := entityext.DecodeSettings[providerSettings](cfg.Settings)
	if err != nil {
		return nil, err
	}
	clientSecret, err := oauthkit.ClientSecret(cfg.Secret)
	if err != nil {
		return nil, fmt.Errorf("the secret of the oidc instance %q: %w", cfg.Slug, err)
	}
	scopes := s.Scopes
	if scopes == nil {
		scopes = DefaultScopes()
	}
	return NewMethod(env, Config{
		Issuer: s.Issuer, ClientID: s.ClientID, ClientSecret: clientSecret, Scopes: scopes, ResponseMode: s.ResponseMode, UsernameClaim: s.UsernameClaim, AllowInsecureHTTP: s.AllowInsecureHTTP,
	})
}
