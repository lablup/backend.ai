package app_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	goldap "github.com/go-ldap/ldap/v3"
)

// Protocol numbers of the requests and responses the fake directory handles.
const (
	ldapOpBindRequest     = 0
	ldapOpBindResponse    = 1
	ldapOpUnbindRequest   = 2
	ldapOpSearchRequest   = 3
	ldapOpSearchEntry     = 4
	ldapOpSearchDone      = 5
	ldapOpExtendedRequest = 23
	ldapOpExtendedResp    = 24
	ldapStartTLSOID       = "1.3.6.1.4.1.1466.20037"
	ldapResultSuccess     = 0
	ldapResultInvalidCred = 49
)

// ldapEntry is an entry of the fake directory.
type ldapEntry struct {
	dn       string
	password string
	attrs    map[string][][]byte
}

func (e ldapEntry) has(attr, value string) bool {
	for name, vals := range e.attrs {
		if !strings.EqualFold(name, attr) {
			continue
		}
		for _, v := range vals {
			if strings.EqualFold(string(v), value) {
				return true
			}
		}
	}
	return false
}

func (e ldapEntry) present(attr string) bool {
	for name, vals := range e.attrs {
		if strings.EqualFold(name, attr) && len(vals) > 0 {
			return true
		}
	}
	return false
}

// fakeLDAPDirectory is an in-memory LDAP server over TCP that does simple binds, searches with
// equality, presence, and, or and not filters, and StartTLS.
type fakeLDAPDirectory struct {
	t         *testing.T
	ln        net.Listener
	cert      tls.Certificate
	CAPEM     string
	tlsOnConn bool

	mu        sync.Mutex
	entries   []ldapEntry
	serviceDN string
	servicePW string
	binds     []string
	userBinds []string
	refuseTLS bool
}

func newFakeLDAPDirectory(t *testing.T, tlsOnConn bool) *fakeLDAPDirectory {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, IsCA: true, DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	d := &fakeLDAPDirectory{
		t: t, ln: ln, tlsOnConn: tlsOnConn,
		cert:  tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		CAPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
	}
	t.Cleanup(func() { _ = ln.Close() })
	go d.serve()
	return d
}

func (d *fakeLDAPDirectory) port() string {
	_, port, _ := net.SplitHostPort(d.ln.Addr().String())
	return port
}

func (d *fakeLDAPDirectory) set(entries []ldapEntry, serviceDN, servicePW string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.entries, d.serviceDN, d.servicePW = entries, serviceDN, servicePW
}

func (d *fakeLDAPDirectory) setEntries(entries []ldapEntry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.entries = entries
}

func (d *fakeLDAPDirectory) refuseStartTLS() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.refuseTLS = true
}

// bindAttempts are the binds the directory got, each as "dn NUL password".
func (d *fakeLDAPDirectory) bindAttempts() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.binds...)
}

func (d *fakeLDAPDirectory) userBindDNs() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.userBinds...)
}

func (d *fakeLDAPDirectory) serve() {
	for {
		c, err := d.ln.Accept()
		if err != nil {
			return
		}
		go d.handle(c)
	}
}

func (d *fakeLDAPDirectory) handle(c net.Conn) {
	defer func() { _ = c.Close() }()
	if d.tlsOnConn {
		c = tls.Server(c, &tls.Config{Certificates: []tls.Certificate{d.cert}, MinVersion: tls.VersionTLS12})
	}
	for {
		p, err := ber.ReadPacket(c)
		if err != nil {
			return
		}
		if len(p.Children) < 2 {
			return
		}
		id, _ := p.Children[0].Value.(int64)
		op := p.Children[1]
		switch int(op.Tag) {
		case ldapOpBindRequest:
			d.bind(c, id, op)
		case ldapOpSearchRequest:
			d.search(c, id, op)
		case ldapOpExtendedRequest:
			next, ok := d.extended(c, id, op)
			if !ok {
				return
			}
			c = next
		case ldapOpUnbindRequest:
			return
		default:
			return
		}
	}
}

func ldapEnvelope(id int64, op *ber.Packet) *ber.Packet {
	p := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "LDAP Message")
	p.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, id, "MessageID"))
	p.AppendChild(op)
	return p
}

func ldapResult(tag ber.Tag, code int64, msg string) *ber.Packet {
	op := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tag, nil, "Result")
	op.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, code, "resultCode"))
	op.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", "matchedDN"))
	op.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, msg, "diagnostic"))
	return op
}

func (d *fakeLDAPDirectory) send(c net.Conn, p *ber.Packet) {
	if _, err := c.Write(p.Bytes()); err != nil {
		d.t.Logf("fake directory write: %v", err)
	}
}

func (d *fakeLDAPDirectory) bind(c net.Conn, id int64, op *ber.Packet) {
	dn := op.Children[1].Data.String()
	pw := op.Children[2].Data.String()
	ok := d.checkBind(dn, pw)
	code := int64(ldapResultSuccess)
	if !ok {
		code = ldapResultInvalidCred
	}
	d.send(c, ldapEnvelope(id, ldapResult(ldapOpBindResponse, code, "")))
}

// checkBind tells whether the bind succeeds and records a bind of a user.
func (d *fakeLDAPDirectory) checkBind(dn, pw string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.binds = append(d.binds, dn+"\x00"+pw)
	switch {
	case dn == "" && pw == "":
		return true
	case dn == d.serviceDN:
		return pw == d.servicePW
	}
	d.userBinds = append(d.userBinds, dn)
	for _, e := range d.entries {
		if e.dn == dn && pw != "" && e.password == pw {
			return true
		}
	}
	return false
}

// refuses tells whether StartTLS is refused.
func (d *fakeLDAPDirectory) refuses() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.refuseTLS
}

// matching returns the entries a search reads: the base entry for a base scope, else the entries
// the filter matches.
func (d *fakeLDAPDirectory) matching(scope int64, base string, filter string) []ldapEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	var matched []ldapEntry
	for _, e := range d.entries {
		if scope == 0 {
			matched = append(matched, ldapEntry{dn: base})
			break
		}
		if evalLDAPFilter(e, filter) {
			matched = append(matched, e)
		}
	}
	return matched
}

// Close stops the listener.
func (d *fakeLDAPDirectory) Close() error { return d.ln.Close() }

func (d *fakeLDAPDirectory) extended(c net.Conn, id int64, op *ber.Packet) (net.Conn, bool) {
	oid := op.Children[0].Data.String()
	if oid != ldapStartTLSOID || d.refuses() {
		d.send(c, ldapEnvelope(id, ldapResult(ldapOpExtendedResp, 2, "protocol error")))
		return c, false
	}
	d.send(c, ldapEnvelope(id, ldapResult(ldapOpExtendedResp, ldapResultSuccess, "")))
	return tls.Server(c, &tls.Config{Certificates: []tls.Certificate{d.cert}, MinVersion: tls.VersionTLS12}), true
}

func (d *fakeLDAPDirectory) search(c net.Conn, id int64, op *ber.Packet) {
	filter, err := goldap.DecompileFilter(op.Children[6])
	if err != nil {
		d.send(c, ldapEnvelope(id, ldapResult(ldapOpSearchDone, 2, "bad filter")))
		return
	}
	wantAttrs := op.Children[7].Children
	scope, _ := op.Children[1].Value.(int64)
	matched := d.matching(scope, op.Children[0].Data.String(), filter)
	limit, _ := op.Children[3].Value.(int64)
	for i, e := range matched {
		if limit > 0 && int64(i) >= limit {
			d.send(c, ldapEnvelope(id, ldapResult(ldapOpSearchDone, goldap.LDAPResultSizeLimitExceeded, "")))
			return
		}
		d.send(c, ldapEnvelope(id, ldapEntryPacket(e, wantAttrs)))
	}
	d.send(c, ldapEnvelope(id, ldapResult(ldapOpSearchDone, ldapResultSuccess, "")))
}

func ldapEntryPacket(e ldapEntry, want []*ber.Packet) *ber.Packet {
	op := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldapOpSearchEntry, nil, "Entry")
	op.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, e.dn, "DN"))
	attrs := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "Attributes")
	for _, w := range want {
		name := w.Data.String()
		for have, vals := range e.attrs {
			if !strings.EqualFold(have, name) {
				continue
			}
			attr := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "Attribute")
			attr.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, have, "Type"))
			set := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "Vals")
			for _, v := range vals {
				set.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, string(v), "Val"))
			}
			attr.AppendChild(set)
			attrs.AppendChild(attr)
		}
	}
	op.AppendChild(attrs)
	return op
}

// evalLDAPFilter evaluates the text form of a filter that DecompileFilter writes.
func evalLDAPFilter(e ldapEntry, f string) bool {
	ok, rest := evalLDAPTerm(e, f)
	return ok && rest == ""
}

func evalLDAPTerm(e ldapEntry, f string) (bool, string) {
	if !strings.HasPrefix(f, "(") {
		return false, f
	}
	f = f[1:]
	switch {
	case strings.HasPrefix(f, "&"), strings.HasPrefix(f, "|"):
		and := f[0] == '&'
		f = f[1:]
		result := and
		for strings.HasPrefix(f, "(") {
			var ok bool
			ok, f = evalLDAPTerm(e, f)
			if and {
				result = result && ok
			} else {
				result = result || ok
			}
		}
		return result, strings.TrimPrefix(f, ")")
	case strings.HasPrefix(f, "!"):
		ok, rest := evalLDAPTerm(e, f[1:])
		return !ok, strings.TrimPrefix(rest, ")")
	}
	end := strings.Index(f, ")")
	item := f[:end]
	attr, value, _ := strings.Cut(item, "=")
	if value == "*" {
		return e.present(attr), f[end+1:]
	}
	return e.has(attr, unescapeLDAP(value)), f[end+1:]
}

// unescapeLDAP reads the \xx escapes of a filter value.
func unescapeLDAP(v string) string {
	var out []byte
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' && i+2 < len(v) {
			if b, err := hex.DecodeString(v[i+1 : i+3]); err == nil {
				out = append(out, b...)
				i += 2
				continue
			}
		}
		out = append(out, v[i])
	}
	return string(out)
}
