package ldap

import (
	"crypto/tls"
	"net"
	"strings"
	"time"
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

// Conn is one connection to the directory, made by Directory.Wrap. Its signature uses the types of
// the standard library only, so an implementation outside this package (an LDAP library behind
// `service/ldapclient`) satisfies it without importing the plugin.
//
//   - StartTLS upgrades the connection before any bind.
//   - Bind returns false for a bind the directory refuses (wrong password, an account that may not
//     bind) and an error for a connection or protocol failure.
//   - Search returns the entries by DN, each with its attributes' raw values. It asks for at most
//     SizeLimit entries and returns those it got when there are more.
//   - Close ends the connection.
type Conn = interface {
	StartTLS(cfg *tls.Config) error
	Bind(dn, password string) (bool, error)
	Search(req SearchRequest) (map[string]map[string][][]byte, error)
	Close()
}

// Directory makes a Conn over a connection the plugin opened (TLS already when tlsConn is true),
// so the plugin, not the library, dials through `Env.Dialer`. The implementation is given to the
// Provider by the assembly.
type Directory interface {
	Wrap(raw net.Conn, tlsConn bool, timeout time.Duration) Conn
}

// Entry is an entry a search found.
type Entry struct {
	DN         string
	Attributes map[string][][]byte
}

// Value is the first value of an attribute as text, empty when the entry has none. The name is
// matched without regard to case.
func (e Entry) Value(name string) string {
	if v := e.Values(name); len(v) > 0 {
		return v[0]
	}
	return ""
}

// Values are the values of an attribute as text.
func (e Entry) Values(name string) []string {
	var out []string
	for _, raw := range e.raw(name) {
		out = append(out, string(raw))
	}
	return out
}

// RawValue is the first value of an attribute as bytes, nil when the entry has none.
func (e Entry) RawValue(name string) []byte {
	if raw := e.raw(name); len(raw) > 0 {
		return raw[0]
	}
	return nil
}

func (e Entry) raw(name string) [][]byte {
	for k, v := range e.Attributes {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return nil
}

// escapeFilter escapes a value for a filter (RFC 4515): the characters that make a filter and
// every byte of a multi-byte character.
func escapeFilter(v string) string {
	const hexDigits = "0123456789abcdef"
	var b strings.Builder
	for i := range len(v) {
		c := v[i]
		switch {
		case c == '*' || c == '(' || c == ')' || c == '\\' || c == 0 || c >= 0x80:
			b.WriteByte('\\')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0f])
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
