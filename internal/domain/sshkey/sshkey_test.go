package sshkey_test

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
)

func wireString(b []byte, s []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, uint32(len(s)))
	return append(b, s...)
}

func wireMpint(b []byte, n *big.Int) []byte {
	v := n.Bytes()
	if v[0]&0x80 != 0 {
		v = append([]byte{0}, v...)
	}
	return wireString(b, v)
}

func line(typ string, blob []byte) string {
	return typ + " " + base64.StdEncoding.EncodeToString(blob)
}

func ed25519Key(t *testing.T) []byte {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return wireString(wireString(nil, []byte("ssh-ed25519")), pub)
}

func rsaKey(t *testing.T, bits int) []byte {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	b := wireString(nil, []byte("ssh-rsa"))
	b = wireMpint(b, big.NewInt(int64(k.E)))
	return wireMpint(b, k.N)
}

func ecdsaKey(t *testing.T, typ, curveName string, curve elliptic.Curve) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := k.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	b := wireString(nil, []byte(typ))
	b = wireString(b, []byte(curveName))
	return wireString(b, pub)
}

func TestParsePublicKeyAcceptsTheKeyTypes(t *testing.T) {
	ed := ed25519Key(t)
	skEd := wireString(wireString(nil, []byte("sk-ssh-ed25519@openssh.com")), ed[len(ed)-32:])
	skEd = wireString(skEd, []byte("ssh:"))
	skEc := wireString(ecdsaKey(t, "sk-ecdsa-sha2-nistp256@openssh.com", "nistp256", elliptic.P256()), []byte("ssh:"))
	cases := map[string]string{
		"sk ecdsa":     line("sk-ecdsa-sha2-nistp256@openssh.com", skEc),
		"ed25519":      line("ssh-ed25519", ed),
		"rsa":          line("ssh-rsa", rsaKey(t, 1024)),
		"ecdsa 256":    line("ecdsa-sha2-nistp256", ecdsaKey(t, "ecdsa-sha2-nistp256", "nistp256", elliptic.P256())),
		"ecdsa 384":    line("ecdsa-sha2-nistp384", ecdsaKey(t, "ecdsa-sha2-nistp384", "nistp384", elliptic.P384())),
		"ecdsa 521":    line("ecdsa-sha2-nistp521", ecdsaKey(t, "ecdsa-sha2-nistp521", "nistp521", elliptic.P521())),
		"sk ed25519":   line("sk-ssh-ed25519@openssh.com", skEd),
		"with comment": line("ssh-ed25519", ed) + " me@host",
		"padded":       "  " + line("ssh-ed25519", ed) + "\n",
	}
	for n, in := range cases {
		got, err := sshkey.ParsePublicKey(in)
		if err != nil || got != strings.TrimSpace(in) {
			t.Errorf("%s: ParsePublicKey = %q, %v", n, got, err)
		}
	}
}

func rsaOfBits(bits int) string {
	n := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
	return line("ssh-rsa", wireMpint(wireMpint(wireString(nil, []byte("ssh-rsa")), big.NewInt(65537)), n))
}

func TestParsePublicKeyCountsTheRSAModulusInBits(t *testing.T) {
	for bits := 1017; bits < sshkey.MinRSAModulusBits; bits++ {
		if got, err := sshkey.ParsePublicKey(rsaOfBits(bits)); err == nil {
			t.Errorf("%d bits: ParsePublicKey = %q, want an error", bits, got)
		}
	}
	if _, err := sshkey.ParsePublicKey(rsaOfBits(sshkey.MinRSAModulusBits)); err != nil {
		t.Errorf("1024 bits: %v", err)
	}
}

func TestParsePublicKeyRejectsABrokenKey(t *testing.T) {
	ed := ed25519Key(t)
	short := wireString(wireString(nil, []byte("ssh-ed25519")), make([]byte, 31))
	rsaShort := wireMpint(wireMpint(wireString(nil, []byte("ssh-rsa")), big.NewInt(65537)), new(big.Int).Lsh(big.NewInt(1), 511))
	ec := ecdsaKey(t, "ecdsa-sha2-nistp256", "nistp256", elliptic.P256())
	wrongCurve := wireString(wireString(nil, []byte("ecdsa-sha2-nistp256")), []byte("nistp384"))
	wrongCurve = wireString(wrongCurve, ec[len(ec)-65:])
	compressed := wireString(wireString(wireString(nil, []byte("ecdsa-sha2-nistp256")), []byte("nistp256")), append([]byte{2}, make([]byte, 32)...))
	badPrefix := slices.Clone(ec)
	badPrefix[len(badPrefix)-65] = 0x05
	cases := map[string]string{
		"empty":            "  ",
		"one field":        "ssh-ed25519",
		"unknown type":     line("ssh-foo", wireString(nil, []byte("ssh-foo"))),
		"not base64":       "ssh-ed25519 !!!",
		"type mismatch":    line("ssh-rsa", ed),
		"short blob":       "ssh-ed25519 AAA=",
		"two lines":        line("ssh-ed25519", ed) + "\n" + line("ssh-ed25519", ed),
		"too long comment": line("ssh-ed25519", ed) + " " + strings.Repeat("x", sshkey.MaxPublicKeyLength),
		"no body":          line("ssh-ed25519", wireString(nil, []byte("ssh-ed25519"))),
		"short ed25519":    line("ssh-ed25519", short),
		"trailing bytes":   line("ssh-ed25519", append(slices.Clone(ed), 0)),
		"short rsa":        line("ssh-rsa", rsaShort),
		"rsa one integer":  line("ssh-rsa", wireMpint(wireString(nil, []byte("ssh-rsa")), big.NewInt(65537))),
		"wrong curve":      line("ecdsa-sha2-nistp256", wrongCurve),
		"compressed point": line("ecdsa-sha2-nistp256", compressed),
		"bad point prefix": line("ecdsa-sha2-nistp256", badPrefix),
		"ecdsa trailing":   line("ecdsa-sha2-nistp256", append(slices.Clone(ec), 0)),
		"sk no app":        line("sk-ssh-ed25519@openssh.com", wireString(wireString(nil, []byte("sk-ssh-ed25519@openssh.com")), ed[len(ed)-32:])),
	}
	for n, in := range cases {
		if got, err := sshkey.ParsePublicKey(in); err == nil {
			t.Errorf("%s: ParsePublicKey = %q, want an error", n, got)
		}
	}
}

func TestValidateBulkIDs(t *testing.T) {
	a := entity.NewFieldID[entity.SSHKeyKind]([16]byte{1})
	b := entity.NewFieldID[entity.SSHKeyKind]([16]byte{2})
	if err := sshkey.ValidateBulkIDs([]entity.SSHKeyID{a, b}); err != nil {
		t.Fatalf("two keys: %v", err)
	}
	for n, ids := range map[string][]entity.SSHKeyID{"none": nil, "twice": {a, a}} {
		if err := sshkey.ValidateBulkIDs(ids); err == nil {
			t.Errorf("%s: want an error", n)
		}
	}
}

func TestScopedSearchInputValidate(t *testing.T) {
	u := entity.NewID[entity.UserKind]([16]byte{1})
	if err := (sshkey.ScopedSearchInput{UserIDs: []entity.UserID{u}}).Validate(); err != nil {
		t.Fatalf("one user: %v", err)
	}
	for n, in := range map[string]sshkey.ScopedSearchInput{
		"none":  {},
		"twice": {UserIDs: []entity.UserID{u, u}},
	} {
		if err := in.Validate(); err == nil {
			t.Errorf("%s: want an error", n)
		}
	}
}
