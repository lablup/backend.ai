package clientipmasking_test

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func intp(n int) *int { return &n }

func TestMask(t *testing.T) {
	v4, v6 := netip.MustParseAddr("203.0.113.77"), netip.MustParseAddr("2001:db8:1:2:3:4:5:6")
	tests := []struct {
		name   string
		policy *clientipmasking.Policy
		addr   netip.Addr
		want   string
		stored bool
	}{
		{"no policy", nil, v4, "203.0.113.77", true},
		{"none", &clientipmasking.Policy{Mode: clientipmasking.ModeNone}, v4, "203.0.113.77", true},
		{"drop", &clientipmasking.Policy{Mode: clientipmasking.ModeDrop}, v4, "", false},
		{"truncate default ipv4", &clientipmasking.Policy{Mode: clientipmasking.ModeTruncate}, v4, "203.0.113.0", true},
		{"truncate ipv4 prefix", &clientipmasking.Policy{Mode: clientipmasking.ModeTruncate, IPv4Prefix: intp(16)}, v4, "203.0.0.0", true},
		{"truncate default ipv6", &clientipmasking.Policy{Mode: clientipmasking.ModeTruncate}, v6, "2001:db8:1::", true},
		{"truncate ipv6 prefix", &clientipmasking.Policy{Mode: clientipmasking.ModeTruncate, IPv6Prefix: intp(32)}, v6, "2001:db8::", true},
		{"ipv4 in ipv6", &clientipmasking.Policy{Mode: clientipmasking.ModeTruncate}, netip.MustParseAddr("::ffff:203.0.113.77"), "203.0.113.0", true},
		{"not valid", nil, netip.Addr{}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := clientipmasking.Mask(tt.policy, tt.addr)
			if ok != tt.stored || (ok && got.String() != tt.want) {
				t.Fatalf("Mask = %v, %v; want %q, %v", got, ok, tt.want, tt.stored)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	def := clientipmasking.Policy{TargetType: clientipmasking.TargetDefault, Mode: clientipmasking.ModeDrop}
	audit := clientipmasking.Policy{TargetType: clientipmasking.TargetAuditLogs, Mode: clientipmasking.ModeNone}
	all := []clientipmasking.Policy{def, audit}
	if got := clientipmasking.Resolve(all, clientipmasking.TargetAuditLogs); got == nil || got.Mode != clientipmasking.ModeNone {
		t.Fatalf("the policy of the target = %+v", got)
	}
	if got := clientipmasking.Resolve(all, clientipmasking.TargetLoginHistory); got == nil || got.Mode != clientipmasking.ModeDrop {
		t.Fatalf("the default policy = %+v", got)
	}
	if got := clientipmasking.Resolve([]clientipmasking.Policy{audit}, clientipmasking.TargetLoginHistory); got != nil {
		t.Fatalf("no policy = %+v", got)
	}
}

func TestCreateInputValidate(t *testing.T) {
	ok := clientipmasking.CreateInput{TargetType: clientipmasking.TargetDefault, Mode: clientipmasking.ModeTruncate, IPv4Prefix: intp(32), IPv6Prefix: intp(0)}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]clientipmasking.CreateInput{
		"target":      {TargetType: "x", Mode: clientipmasking.ModeNone},
		"mode":        {TargetType: clientipmasking.TargetDefault, Mode: "x"},
		"ipv4 prefix": {TargetType: clientipmasking.TargetDefault, Mode: clientipmasking.ModeNone, IPv4Prefix: intp(33)},
		"ipv6 prefix": {TargetType: clientipmasking.TargetDefault, Mode: clientipmasking.ModeNone, IPv6Prefix: intp(129)},
	} {
		if err := in.Validate(); !isInvalid(err) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
}

func TestUpdateInputValidate(t *testing.T) {
	if err := (clientipmasking.UpdateInput{IPv4Prefix: patch.Null[int]()}).Validate(); err != nil {
		t.Fatalf("a null prefix = %v", err)
	}
	if err := (clientipmasking.UpdateInput{Mode: patch.Null[clientipmasking.Mode]()}).Validate(); !isInvalid(err) {
		t.Fatalf("a null mode = %v", err)
	}
	if err := (clientipmasking.UpdateInput{IPv6Prefix: patch.Set(129)}).Validate(); !isInvalid(err) {
		t.Fatalf("ipv6 prefix 129 = %v", err)
	}
}

func isInvalid(err error) bool { return err != nil && errors.Is(err, errcode.InvalidInput) }
