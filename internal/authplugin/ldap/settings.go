package ldap

import (
	"crypto/x509"
	"fmt"
	"net/url"
	"strings"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Name is the kind.
const Name entityext.Name = "ldap"

// The values of Settings.SubjectAttribute.
const (
	// SubjectEntryUUID is the `entryUUID` of OpenLDAP.
	SubjectEntryUUID = "entryUUID"
	// SubjectObjectGUID is the `objectGUID` of Active Directory.
	SubjectObjectGUID = "objectGUID"
)

// Defaults of the optional settings.
const (
	defaultUserFilter        = "(uid={username})"
	defaultUsernameAttribute = "uid"
	defaultEmailAttribute    = "mail"
	defaultNameAttribute     = "cn"
	defaultGroupAttribute    = "memberOf"
)

// usernameToken is replaced with the entered name, escaped for a filter.
const usernameToken = "{username}"

// Settings is the `settings` of an instance of the kind ldap.
type Settings struct {
	URL               string `json:"url" description:"address of the directory: ldap://host[:389] (StartTLS) or ldaps://host[:636]"`
	CACert            string `json:"ca_cert,omitempty" description:"PEM of the CA that signed the certificate of the directory; the system roots when empty"`
	BindDN            string `json:"bind_dn,omitempty" description:"DN of the service account that searches the entries; the search is anonymous when empty"`
	BaseDN            string `json:"base_dn" description:"DN the entries are searched under"`
	UserFilter        string `json:"user_filter,omitempty" description:"filter of the entry of an entered name, {username} is the escaped name" default:"(uid={username})"`
	ActiveFilter      string `json:"active_filter,omitempty" description:"filter an entry that may log in matches, added to the search of the login and of the recheck"`
	SubjectAttribute  string `json:"subject_attribute,omitempty" description:"attribute of the immutable id of an entry" default:"entryUUID" enum:"entryUUID,objectGUID"`
	UsernameAttribute string `json:"username_attribute,omitempty" description:"attribute of the user name" default:"uid"`
	EmailAttribute    string `json:"email_attribute,omitempty" description:"attribute of the email" default:"mail"`
	NameAttribute     string `json:"name_attribute,omitempty" description:"attribute of the full name" default:"cn"`
	GroupAttribute    string `json:"group_attribute,omitempty" description:"attribute of the groups, provided as the claim groups" default:"memberOf"`
	EmailVerified     bool   `json:"email_verified,omitempty" description:"take the email of the entry as verified, which lets the instance link by email (trusted_email_link) and lets a user it creates accept and reject a share offered to that email; while off, a user it creates can do neither" default:"false"`
	UsernameLabel     string `json:"username_label,omitempty" description:"label of the name input"`
	PasswordLabel     string `json:"password_label,omitempty" description:"label of the password input"`
}

// Secret is the `secret` of an instance of the kind ldap.
type Secret struct {
	BindPassword string `json:"bind_password,omitempty" description:"password of the service account, required with bind_dn"`
}

// withDefaults fills the optional settings.
func (s Settings) withDefaults() Settings {
	fill := func(v *string, def string) {
		if *v == "" {
			*v = def
		}
	}
	fill(&s.UserFilter, defaultUserFilter)
	fill(&s.SubjectAttribute, SubjectEntryUUID)
	fill(&s.UsernameAttribute, defaultUsernameAttribute)
	fill(&s.EmailAttribute, defaultEmailAttribute)
	fill(&s.NameAttribute, defaultNameAttribute)
	fill(&s.GroupAttribute, defaultGroupAttribute)
	return s
}

// target is the parsed address of the directory.
type target struct {
	host string
	addr string
	tls  bool
}

func parseURL(raw string) (target, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return target{}, fmt.Errorf("url is not an address")
	}
	if (u.Scheme != "ldap" && u.Scheme != "ldaps") || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return target{}, fmt.Errorf("url must be ldap://host[:port] or ldaps://host[:port]")
	}
	port := u.Port()
	if port == "" {
		port = "389"
		if u.Scheme == "ldaps" {
			port = "636"
		}
	}
	return target{host: u.Hostname(), addr: hostPort(u.Hostname(), port), tls: u.Scheme == "ldaps"}, nil
}

func hostPort(host, port string) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}

// rules checks the settings a shape cannot.
func rules(s Settings) entityext.FieldErrors {
	var errs entityext.FieldErrors
	bad := func(path, msg string) {
		errs = append(errs, entityext.FieldError{Path: path, Rule: "invalid", Msg: msg})
	}
	if _, err := parseURL(s.URL); err != nil {
		bad("url", err.Error())
	}
	if strings.TrimSpace(s.BaseDN) == "" {
		bad("base_dn", "base_dn is required")
	}
	if s.UserFilter != "" && !strings.Contains(s.UserFilter, usernameToken) {
		bad("user_filter", "user_filter must contain "+usernameToken)
	}
	if s.CACert != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(s.CACert)) {
		bad("ca_cert", "ca_cert holds no PEM certificate")
	}
	switch s.SubjectAttribute {
	case "", SubjectEntryUUID, SubjectObjectGUID:
	default:
		bad("subject_attribute", "subject_attribute is entryUUID or objectGUID")
	}
	return errs
}

// Provider is the kind ldap. Directory is the LDAP client the plugin talks through; the assembly
// gives it, so this package imports no LDAP library.
type Provider struct {
	Directory Directory
}

// checkServiceAccount checks that the service account is whole: a bind DN needs its password, a
// password needs its bind DN, and neither is an anonymous search. The password of a bind that
// has none is never sent, since a bind with an empty password is an unauthenticated bind.
func checkServiceAccount(s Settings, secret Secret) error {
	switch {
	case s.BindDN != "" && secret.BindPassword == "":
		return entityext.FieldErrors{{Path: "bind_dn", Rule: "invalid", Msg: "bind_dn needs the secret bind_password"}}
	case s.BindDN == "" && secret.BindPassword != "":
		return entityext.FieldErrors{{Path: "bind_dn", Rule: "invalid", Msg: "the secret bind_password needs bind_dn"}}
	}
	return nil
}

// Descriptor declares the kind ldap. It provides the claim `groups`.
func (Provider) Descriptor() authplugin.Descriptor {
	settings, err := entityext.NewShape(rules)
	if err != nil {
		// The shape is a fixed struct: a failure here is a programming error.
		panic(fmt.Errorf("ldap settings shape: %w", err))
	}
	secret, err := entityext.NewShape[Secret](nil)
	if err != nil {
		panic(fmt.Errorf("ldap secret shape: %w", err))
	}
	return authplugin.Descriptor{Name: Name, Settings: settings, Secret: secret, Claims: []string{claimGroups}}
}

// claimGroups is the claim of the values of the group attribute.
const claimGroups = "groups"
