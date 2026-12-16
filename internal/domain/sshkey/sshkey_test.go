package sshkey_test

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
)

// blob is the wire form of a key of kind typ with a payload.
func blob(typ string) string {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(typ)))
	b = append(b, typ...)
	b = binary.BigEndian.AppendUint32(b, 4)
	b = append(b, 1, 2, 3, 4)
	return base64.StdEncoding.EncodeToString(b)
}

func TestParsePublicKey(t *testing.T) {
	cases := map[string]struct {
		in      string
		want    string
		wantErr bool
	}{
		"ed25519":          {in: "ssh-ed25519 " + blob("ssh-ed25519"), want: "ssh-ed25519 " + blob("ssh-ed25519")},
		"with comment":     {in: "  ssh-rsa " + blob("ssh-rsa") + " me@host\n", want: "ssh-rsa " + blob("ssh-rsa") + " me@host"},
		"empty":            {in: "  ", wantErr: true},
		"one field":        {in: "ssh-ed25519", wantErr: true},
		"unknown type":     {in: "ssh-foo " + blob("ssh-foo"), wantErr: true},
		"not base64":       {in: "ssh-ed25519 !!!", wantErr: true},
		"type mismatch":    {in: "ssh-ed25519 " + blob("ssh-rsa"), wantErr: true},
		"short blob":       {in: "ssh-ed25519 AAA=", wantErr: true},
		"two lines":        {in: "ssh-ed25519 " + blob("ssh-ed25519") + "\nssh-ed25519 " + blob("ssh-ed25519"), wantErr: true},
		"too long comment": {in: "ssh-ed25519 " + blob("ssh-ed25519") + " " + strings.Repeat("x", sshkey.MaxPublicKeyLength), wantErr: true},
	}
	for n, c := range cases {
		t.Run(n, func(t *testing.T) {
			got, err := sshkey.ParsePublicKey(c.in)
			if (err != nil) != c.wantErr {
				t.Fatalf("ParsePublicKey = %v, want error %v", err, c.wantErr)
			}
			if got != c.want {
				t.Fatalf("ParsePublicKey = %q, want %q", got, c.want)
			}
		})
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
