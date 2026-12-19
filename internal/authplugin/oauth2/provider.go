package oauth2

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/oauthkit"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Kind is the name of the kind oauth2.
const Kind entityext.Name = "oauth2"

// providerSettings is the `settings` of an instance of the kind oauth2.
type providerSettings struct {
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

// providerSecret is the `secret` of an instance of the kind oauth2.
type providerSecret struct {
	ClientSecret string `json:"client_secret,omitempty" description:"client secret registered at the provider; leave it out for a public client"`
}

func rules(s providerSettings) entityext.FieldErrors {
	errs := oauthkit.EndpointRule("authorization_url", s.AuthorizationURL, s.AllowInsecureHTTP)
	errs = append(errs, oauthkit.EndpointRule("token_url", s.TokenURL, s.AllowInsecureHTTP)...)
	errs = append(errs, oauthkit.EndpointRule("userinfo_url", s.UserinfoURL, s.AllowInsecureHTTP)...)
	if s.ClientID == "" {
		errs = append(errs, entityext.FieldError{Path: "client_id", Rule: "required", Msg: "must not be empty"})
	}
	return errs
}

// Provider is the kind oauth2.
type Provider struct{}

// Descriptor declares the kind oauth2.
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
		return nil, fmt.Errorf("the secret of the oauth2 instance %q: %w", cfg.Slug, err)
	}
	issuer := s.Issuer
	if issuer == "" {
		issuer = s.AuthorizationURL
	}
	return NewMethod(env, Config{
		Issuer: issuer, AuthorizationURL: s.AuthorizationURL, TokenURL: s.TokenURL, UserinfoURL: s.UserinfoURL, ClientID: s.ClientID,
		ClientSecret: clientSecret, Scopes: s.Scopes, SubjectField: s.SubjectField, UsernameField: s.UsernameField, EmailField: s.EmailField,
		VerifiedField: s.VerifiedField, NameField: s.NameField, AllowInsecureHTTP: s.AllowInsecureHTTP,
	})
}
