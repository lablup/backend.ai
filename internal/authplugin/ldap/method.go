package ldap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// requestTimeout bounds one request to the directory.
const requestTimeout = 10 * time.Second

// Configure makes the method of one instance. It opens no connection.
func (p Provider) Configure(env authplugin.Env, cfg authplugin.Config) (authplugin.Method, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	if p.Directory == nil {
		return nil, errors.New("the ldap provider has no directory client")
	}
	s, err := entityext.DecodeSettings[Settings](cfg.Settings)
	if err != nil {
		return nil, err
	}
	s = s.withDefaults()
	if errs := rules(s); len(errs) > 0 {
		return nil, errs
	}
	var secret Secret
	if len(cfg.Secret) > 0 {
		if err := json.Unmarshal(cfg.Secret, &secret); err != nil {
			return nil, errors.New("the secret of the ldap instance does not decode")
		}
	}
	if err := checkServiceAccount(s, secret); err != nil {
		return nil, err
	}
	t, err := parseURL(s.URL)
	if err != nil {
		return nil, err
	}
	tlsCfg := &tls.Config{ServerName: t.host, MinVersion: tls.VersionTLS12}
	if s.CACert != "" {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM([]byte(s.CACert))
		tlsCfg.RootCAs = pool
	}
	return &method{env: env, dir: p.Directory, s: s, secret: secret, target: t, tls: tlsCfg}, nil
}

type method struct {
	env    authplugin.Env
	dir    Directory
	s      Settings
	secret Secret
	target target
	tls    *tls.Config
}

// Issuer is the issuer of the Assertion. An instance is told apart by its id, not by the issuer.
const Issuer = "ldap"

func (m *method) issuer() string { return Issuer }

// conn is a bound connection of one request. Close ends it, and Stop ends it when the context of
// the request ends.
type conn struct {
	Conn
	unhook func() bool
}

// Stop closes the connection: the request was cancelled.
func (c *conn) Stop() { c.Conn.Close() }

// Close ends the connection and the hook of the context.
func (c *conn) Close() {
	c.unhook()
	c.Stop()
}

// connect opens a connection to the directory, with TLS or StartTLS, and binds as the service
// account. The caller closes it. A failure is ErrUnavailable: the directory cannot answer, or the
// service account does not bind, which is the configuration and not the account of the user.
func (m *method) connect(ctx context.Context) (_ *conn, err error) {
	var raw net.Conn
	if m.target.tls {
		raw, err = m.env.Dialer.DialTLSContext(ctx, "tcp", m.target.addr, m.tls.Clone())
	} else {
		raw, err = m.env.Dialer.DialContext(ctx, "tcp", m.target.addr)
	}
	if err != nil {
		return nil, unavailable("connect", err)
	}
	c := &conn{Conn: m.dir.Wrap(raw, m.target.tls, requestTimeout)}
	c.unhook = context.AfterFunc(ctx, c.Stop)
	defer func() {
		if err != nil {
			c.Close()
		}
	}()
	if !m.target.tls {
		if err := c.StartTLS(m.tls.Clone()); err != nil {
			return nil, unavailable("start TLS", err)
		}
	}
	if m.s.BindDN != "" {
		ok, err := c.Bind(m.s.BindDN, m.secret.BindPassword)
		if err != nil {
			return nil, unavailable("bind the service account", err)
		}
		if !ok {
			return nil, unavailable("bind the service account", errors.New("the directory refused the bind"))
		}
	}
	return c, nil
}

// unavailable wraps the error of a step of the connection. The message holds no secret value.
func unavailable(step string, err error) error {
	return fmt.Errorf("%w: ldap %s: %v", authplugin.ErrUnavailable, step, err)
}

// Check connects, binds the service account and reads the base entry.
func (m *method) Check(ctx context.Context) error {
	l, err := m.connect(ctx)
	if err != nil {
		return err
	}
	defer l.Close()
	if _, err := l.Search(SearchRequest{BaseDN: m.s.BaseDN, Filter: "(objectClass=*)", Attributes: []string{"1.1"}, SizeLimit: 1, TimeLimit: requestTimeout}); err != nil {
		return unavailable("read the base DN", err)
	}
	return nil
}

// Authenticate finds the entry of the name and binds as it with the password. A name with no
// entry, an ambiguous name and a wrong password are ErrInvalidCredentials. An empty password is
// refused before any request, as a bind with one is an unauthenticated bind.
func (m *method) Authenticate(ctx context.Context, c authplugin.Credential) (authplugin.Assertion, error) {
	if c.Username == "" || c.Password == "" {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	l, err := m.connect(ctx)
	if err != nil {
		return authplugin.Assertion{}, err
	}
	defer l.Close()
	filter := m.activeAnd(strings.ReplaceAll(m.s.UserFilter, usernameToken, escapeFilter(c.Username)))
	entry, found, err := m.find(l, filter)
	if err != nil {
		return authplugin.Assertion{}, err
	}
	if !found {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	ok, err := l.Bind(entry.DN, c.Password)
	if err != nil {
		return authplugin.Assertion{}, unavailable("bind the user", err)
	}
	if !ok {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	return m.assertion(entry)
}

// Continue has no extra input to take.
func (*method) Continue(context.Context, authplugin.Continuation) (authplugin.Assertion, error) {
	return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
}

// Refresh asks the directory whether the entry of the identity still exists and matches the
// active filter. The directory keeps no refresh token, so the Session needs none.
func (m *method) Refresh(ctx context.Context, s authplugin.Session) (authplugin.Refreshed, error) {
	if s.Subject == "" {
		return authplugin.Refreshed{}, authplugin.ErrRevoked
	}
	filter, ok := m.subjectFilter(s.Subject)
	if !ok {
		return authplugin.Refreshed{}, authplugin.ErrRevoked
	}
	l, err := m.connect(ctx)
	if err != nil {
		return authplugin.Refreshed{}, err
	}
	defer l.Close()
	_, found, err := m.find(l, m.activeAnd(filter))
	switch {
	case err != nil:
		return authplugin.Refreshed{}, err
	case !found:
		return authplugin.Refreshed{}, authplugin.ErrRevoked
	}
	return authplugin.Refreshed{}, nil
}

// activeAnd adds the active filter to a filter.
func (m *method) activeAnd(filter string) string {
	if m.s.ActiveFilter == "" {
		return filter
	}
	return "(&" + filter + m.s.ActiveFilter + ")"
}

// attributes are what a search reads of an entry.
func (m *method) attributes() []string {
	return []string{m.s.SubjectAttribute, m.s.UsernameAttribute, m.s.EmailAttribute, m.s.NameAttribute, m.s.GroupAttribute}
}

// find returns the one entry the filter matches. The bool is false for no entry and for more
// than one: the entry the name or the subject names is not there or is not one.
func (m *method) find(l *conn, filter string) (Entry, bool, error) {
	found, err := l.Search(SearchRequest{BaseDN: m.s.BaseDN, Subtree: true, Filter: filter, Attributes: m.attributes(), SizeLimit: 2, TimeLimit: requestTimeout})
	if err != nil {
		return Entry{}, false, unavailable("search", err)
	}
	switch len(found) {
	case 0:
		return Entry{}, false, nil
	case 1:
		for dn, attrs := range found {
			return Entry{DN: dn, Attributes: attrs}, true, nil
		}
	}
	m.env.Logger.Warn("ldap: more than one entry matches", "base_dn", m.s.BaseDN)
	return Entry{}, false, nil
}

// assertion makes the Assertion of an entry.
func (m *method) assertion(e Entry) (authplugin.Assertion, error) {
	subject, err := m.subject(e)
	if err != nil {
		return authplugin.Assertion{}, err
	}
	email := e.Value(m.s.EmailAttribute)
	a := authplugin.Assertion{
		Issuer:  m.issuer(),
		Subject: subject,
		Profile: authplugin.Profile{
			Username: e.Value(m.s.UsernameAttribute),
			Email:    email,
			// The directory is the authority of the address of its entries.
			EmailVerified: m.s.EmailVerified && email != "",
			FullName:      e.Value(m.s.NameAttribute),
		},
	}
	if groups := e.Values(m.s.GroupAttribute); len(groups) > 0 {
		raw, err := json.Marshal(groups)
		if err != nil {
			return authplugin.Assertion{}, fmt.Errorf("encode the groups of the entry: %w", err)
		}
		a.Claims = map[string]json.RawMessage{claimGroups: raw}
	}
	return a, nil
}
