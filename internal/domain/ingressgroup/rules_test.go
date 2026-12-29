package ingressgroup_test

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
)

func check(t *testing.T, name string, err error, ok bool) {
	t.Helper()
	if ok {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		return
	}
	if k, found := errcode.KindOf(err); !found || k != errcode.InvalidInput {
		t.Errorf("%s: got %v, want InvalidInput", name, err)
	}
}

func TestEnumsAndName(t *testing.T) {
	check(t, "public", ingressgroup.CheckPurpose(errcode.Create, ingressgroup.PurposePublic), true)
	check(t, "purpose", ingressgroup.CheckPurpose(errcode.Create, "open"), false)
	check(t, "internal", ingressgroup.CheckNetwork(errcode.Create, ingressgroup.NetworkInternal), true)
	check(t, "network", ingressgroup.CheckNetwork(errcode.Create, "lan"), false)
	check(t, "name", ingressgroup.CheckName(errcode.Create, strings.Repeat("a", ingressgroup.MaxNameLength)), true)
	check(t, "empty name", ingressgroup.CheckName(errcode.Create, ""), false)
	check(t, "long name", ingressgroup.CheckName(errcode.Create, strings.Repeat("a", ingressgroup.MaxNameLength+1)), false)
}

func TestWildcardDomain(t *testing.T) {
	long := strings.Repeat(strings.Repeat("a", 62)+".", 3)
	cases := map[string]bool{
		"apps.example.com": true, "a-1.io": true, long[:len(long)-1]: true,
		"": false, "example": false, "*.example.com": false, "Apps.example.com": false,
		"-a.example.com": false, "a-.example.com": false, "a..com": false,
		"example.com.": false, strings.Repeat("a", 64) + ".com": false, long + "com": false,
	}
	for domain, ok := range cases {
		check(t, domain, ingressgroup.CheckWildcardDomain(errcode.Create, domain), ok)
	}
}

func TestPortPool(t *testing.T) {
	ports := func(n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = 1000 + i
		}
		return out
	}
	cases := []struct {
		name string
		pool ingressgroup.PortPool
		ok   bool
	}{
		{"empty", ingressgroup.PortPool{}, true},
		{"both", ingressgroup.PortPool{HTTPS: []int{443, 8443}, TCP: []int{1, 65535}}, true},
		{"zero", ingressgroup.PortPool{HTTPS: []int{0}}, false},
		{"over", ingressgroup.PortPool{TCP: []int{65536}}, false},
		{"twice", ingressgroup.PortPool{HTTPS: []int{80, 80}}, false},
		{"both protocols", ingressgroup.PortPool{HTTPS: []int{80}, TCP: []int{80}}, false},
		{"tcp 443", ingressgroup.PortPool{TCP: []int{443}}, false},
		{"full without 443", ingressgroup.PortPool{TCP: ports(ingressgroup.MaxListeners - 1)}, true},
		{"no room for 443", ingressgroup.PortPool{TCP: ports(ingressgroup.MaxListeners)}, false},
		{"full with 443", ingressgroup.PortPool{HTTPS: []int{443}, TCP: ports(ingressgroup.MaxListeners - 1)}, true},
		{"over with 443", ingressgroup.PortPool{HTTPS: []int{443}, TCP: ports(ingressgroup.MaxListeners)}, false},
	}
	for _, c := range cases {
		check(t, c.name, ingressgroup.CheckPortPool(errcode.Update, c.pool), c.ok)
	}
}

func TestAllowedClientIPs(t *testing.T) {
	prefix := netip.MustParsePrefix
	cases := []struct {
		name string
		in   []netip.Prefix
		ok   bool
	}{
		{"none", nil, true},
		{"both families", []netip.Prefix{prefix("10.0.0.0/8"), prefix("fd00::/8")}, true},
		{"host bits", []netip.Prefix{prefix("10.0.0.1/8")}, false},
		{"zero", []netip.Prefix{{}}, false},
		{"twice", []netip.Prefix{prefix("10.0.0.0/8"), prefix("10.0.0.0/8")}, false},
	}
	for _, c := range cases {
		check(t, c.name, ingressgroup.CheckAllowedClientIPs(errcode.Create, c.in), c.ok)
	}
}
