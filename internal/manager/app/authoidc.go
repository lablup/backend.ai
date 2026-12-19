package app

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/oauth2"
	"github.com/lablup/backend.ai/internal/authplugin/oauthkit"
	"github.com/lablup/backend.ai/internal/authplugin/oidc"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// The kinds of the redirect methods.
const (
	oidcKind   entityext.Name = "oidc"
	oauth2Kind entityext.Name = "oauth2"
)

// oidcSettings is the `settings` of an instance of the kind oidc.
type oidcSettings struct {
	Issuer            string   `json:"issuer" description:"issuer identifier of the IdP; its discovery document is at <issuer>/.well-known/openid-configuration"`
	ClientID          string   `json:"client_id" description:"client id registered at the IdP"`
	Scopes            []string `json:"scopes,omitempty" description:"scopes to ask; must hold openid (default openid, profile, email)"`
	ResponseMode      string   `json:"response_mode,omitempty" enum:"query,form_post" default:"query" description:"how the IdP returns the authorization response: in the query (GET callback) or as a form (POST callback)"`
	UsernameClaim     string   `json:"username_claim,omitempty" default:"preferred_username" description:"claim of the ID token the username comes from"`
	AllowInsecureHTTP bool     `json:"allow_insecure_http,omitempty" default:"false" description:"accept http addresses for the issuer and its endpoints; for an IdP of a local setup only"`
}

// oidcSecret is the `secret` of an instance of the kind oidc.
type oidcSecret struct {
	ClientSecret string `json:"client_secret,omitempty" description:"client secret registered at the IdP; leave it out for a public client"`
}

// oauth2Settings is the `settings` of an instance of the kind oauth2.
type oauth2Settings struct {
	Issuer            string   `json:"issuer,omitempty" description:"name of the provider the subjects belong to; the identity of an account is (instance, issuer, subject), so do not change it after logins (default authorization_url)"`
	AuthorizationURL  string   `json:"authorization_url" description:"authorization endpoint of the provider"`
	TokenURL          string   `json:"token_url" description:"token endpoint of the provider"`
	UserinfoURL       string   `json:"userinfo_url" description:"user info endpoint of the provider, read with the access token"`
	ClientID          string   `json:"client_id" description:"client id registered at the provider"`
	Scopes            []string `json:"scopes,omitempty" description:"scopes to ask"`
	SubjectField      string   `json:"subject_field,omitempty" default:"sub" description:"field of the user info that is the immutable id of the account"`
	UsernameField     string   `json:"username_field,omitempty" default:"preferred_username" description:"field of the user info the username comes from"`
	EmailField        string   `json:"email_field,omitempty" default:"email" description:"field of the user info the email comes from"`
	VerifiedField     string   `json:"email_verified_field,omitempty" default:"email_verified" description:"field of the user info that tells the email is verified"`
	NameField         string   `json:"name_field,omitempty" default:"name" description:"field of the user info the full name comes from"`
	AllowInsecureHTTP bool     `json:"allow_insecure_http,omitempty" default:"false" description:"accept http addresses for the endpoints; for a provider of a local setup only"`
}

// oauth2Secret is the `secret` of an instance of the kind oauth2.
type oauth2Secret struct {
	ClientSecret string `json:"client_secret,omitempty" description:"client secret registered at the provider; leave it out for a public client"`
}

func endpointRule(path, value string, allowHTTP bool) entityext.FieldErrors {
	if err := oauthkit.CheckEndpoint(path, value, allowHTTP); err != nil {
		return entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: err.Error()}}
	}
	return nil
}

func oidcRules(s oidcSettings) entityext.FieldErrors {
	errs := endpointRule("issuer", s.Issuer, s.AllowInsecureHTTP)
	if s.ClientID == "" {
		errs = append(errs, entityext.FieldError{Path: "client_id", Rule: "required", Msg: "must not be empty"})
	}
	if s.Scopes != nil && !slices.Contains(s.Scopes, "openid") {
		errs = append(errs, entityext.FieldError{Path: "scopes", Rule: "invalid", Msg: "must hold openid"})
	}
	return errs
}

func oauth2Rules(s oauth2Settings) entityext.FieldErrors {
	errs := endpointRule("authorization_url", s.AuthorizationURL, s.AllowInsecureHTTP)
	errs = append(errs, endpointRule("token_url", s.TokenURL, s.AllowInsecureHTTP)...)
	errs = append(errs, endpointRule("userinfo_url", s.UserinfoURL, s.AllowInsecureHTTP)...)
	if s.ClientID == "" {
		errs = append(errs, entityext.FieldError{Path: "client_id", Rule: "required", Msg: "must not be empty"})
	}
	return errs
}

// descriptorOf makes the Descriptor of a kind from the struct of its settings and the struct of its
// secret. The shapes are fixed structs: a failure here is a programming error.
func descriptorOf[S, K any](name entityext.Name, rules func(S) entityext.FieldErrors) authplugin.Descriptor {
	settings, err := entityext.NewShape[S](rules)
	if err != nil {
		panic(fmt.Errorf("%s settings shape: %w", name, err))
	}
	secret, err := entityext.NewShape[K](nil)
	if err != nil {
		panic(fmt.Errorf("%s secret shape: %w", name, err))
	}
	return authplugin.Descriptor{Name: name, Settings: settings, Secret: secret, Claims: []string{"groups", "roles"}}
}

// clientSecret reads the client secret of an instance; an instance with no secret is a public client.
func clientSecret(raw json.RawMessage) (string, error) {
	if raw == nil {
		return "", nil
	}
	var v struct {
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	return v.ClientSecret, nil
}

// oidcProvider is the kind oidc: the method is authplugin/oidc.
type oidcProvider struct{}

// Descriptor declares the kind oidc.
func (oidcProvider) Descriptor() authplugin.Descriptor {
	return descriptorOf[oidcSettings, oidcSecret](oidcKind, oidcRules)
}

// Configure makes the method of the instance. It opens no connection.
func (oidcProvider) Configure(env authplugin.Env, cfg authplugin.Config) (authplugin.Method, error) {
	s, err := entityext.DecodeSettings[oidcSettings](cfg.Settings)
	if err != nil {
		return nil, err
	}
	secret, err := clientSecret(cfg.Secret)
	if err != nil {
		return nil, fmt.Errorf("the secret of the oidc instance %q: %w", cfg.Slug, err)
	}
	scopes := s.Scopes
	if scopes == nil {
		scopes = oidc.DefaultScopes()
	}
	return oidc.NewMethod(env, oidc.Config{
		Issuer: s.Issuer, ClientID: s.ClientID, ClientSecret: secret, Scopes: scopes, ResponseMode: s.ResponseMode, UsernameClaim: s.UsernameClaim, AllowInsecureHTTP: s.AllowInsecureHTTP,
	})
}

// oauth2Provider is the kind oauth2: the method is authplugin/oauth2.
type oauth2Provider struct{}

// Descriptor declares the kind oauth2.
func (oauth2Provider) Descriptor() authplugin.Descriptor {
	return descriptorOf[oauth2Settings, oauth2Secret](oauth2Kind, oauth2Rules)
}

// Configure makes the method of the instance. It opens no connection.
func (oauth2Provider) Configure(env authplugin.Env, cfg authplugin.Config) (authplugin.Method, error) {
	s, err := entityext.DecodeSettings[oauth2Settings](cfg.Settings)
	if err != nil {
		return nil, err
	}
	secret, err := clientSecret(cfg.Secret)
	if err != nil {
		return nil, fmt.Errorf("the secret of the oauth2 instance %q: %w", cfg.Slug, err)
	}
	issuer := s.Issuer
	if issuer == "" {
		issuer = s.AuthorizationURL
	}
	return oauth2.NewMethod(env, oauth2.Config{
		Issuer: issuer, AuthorizationURL: s.AuthorizationURL, TokenURL: s.TokenURL, UserinfoURL: s.UserinfoURL, ClientID: s.ClientID,
		ClientSecret: secret, Scopes: s.Scopes, SubjectField: s.SubjectField, UsernameField: s.UsernameField, EmailField: s.EmailField,
		VerifiedField: s.VerifiedField, NameField: s.NameField, AllowInsecureHTTP: s.AllowInsecureHTTP,
	})
}
