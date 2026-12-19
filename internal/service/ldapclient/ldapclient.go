package ldapclientservice

import (
	"crypto/tls"
	"net"
	"time"

	goldap "github.com/go-ldap/ldap/v3"
)

// SearchRequest is one search. It is an alias of an unnamed struct, so the plugin and its client
// name the same type without importing each other.
type SearchRequest = struct {
	BaseDN     string
	Subtree    bool
	Filter     string
	Attributes []string
	SizeLimit  int
	TimeLimit  time.Duration
}

// Conn is the connection of the plugin: see the package comment.
type Conn = interface {
	StartTLS(cfg *tls.Config) error
	Bind(dn, password string) (bool, error)
	Search(req SearchRequest) (map[string]map[string][][]byte, error)
	Close()
}

// Directory makes the connections. Build it with New.
type Directory struct{}

// New returns a Directory.
func New() Directory { return Directory{} }

// Wrap makes a Conn over raw. A connection opened with TLS is tlsConn.
func (Directory) Wrap(raw net.Conn, tlsConn bool, timeout time.Duration) Conn {
	l := goldap.NewConn(raw, tlsConn)
	l.SetTimeout(timeout)
	l.Start()
	return conn{l: l}
}

type conn struct {
	l *goldap.Conn
}

func (c conn) StartTLS(cfg *tls.Config) error { return c.l.StartTLS(cfg) }

// Bind returns false when the directory refuses the bind.
func (c conn) Bind(dn, password string) (bool, error) {
	err := c.l.Bind(dn, password)
	switch {
	case err == nil:
		return true, nil
	case goldap.IsErrorAnyOf(err, goldap.LDAPResultInvalidCredentials, goldap.LDAPResultUnwillingToPerform, goldap.LDAPResultInappropriateAuthentication):
		return false, nil
	}
	return false, err
}

// Search returns the entries by DN. A result cut by the size limit is the entries it got.
func (c conn) Search(r SearchRequest) (map[string]map[string][][]byte, error) {
	scope := goldap.ScopeBaseObject
	if r.Subtree {
		scope = goldap.ScopeWholeSubtree
	}
	req := goldap.NewSearchRequest(r.BaseDN, scope, goldap.NeverDerefAliases, r.SizeLimit, int(r.TimeLimit/time.Second), false, r.Filter, r.Attributes, nil)
	res, err := c.l.Search(req)
	if err != nil && !goldap.IsErrorWithCode(err, goldap.LDAPResultSizeLimitExceeded) {
		return nil, err
	}
	out := map[string]map[string][][]byte{}
	if res == nil {
		return out, nil
	}
	for _, e := range res.Entries {
		attrs := make(map[string][][]byte, len(e.Attributes))
		for _, a := range e.Attributes {
			attrs[a.Name] = a.ByteValues
		}
		out[e.DN] = attrs
	}
	return out, nil
}

// Close ends the connection.
func (c conn) Close() { _ = c.l.Close() }
