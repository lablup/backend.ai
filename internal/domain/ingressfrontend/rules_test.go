package ingressfrontend_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
)

func TestCheckSubdomain(t *testing.T) {
	t.Parallel()
	for name, ok := range map[string]bool{
		"a":                     true,
		"my-app-8888":           true,
		strings.Repeat("a", 63): true,
		strings.Repeat("a", 64): false,
		"":                      false,
		"App":                   false,
		"a.b":                   false,
		"a_b":                   false,
		"-a":                    false,
		"a-":                    false,
	} {
		err := ingressfrontend.CheckSubdomain("session", errcode.Create, name)
		if (err == nil) != ok {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestCheckPort(t *testing.T) {
	t.Parallel()
	pool := []int{8443}
	for port, ok := range map[int]bool{443: true, 8443: true, 80: false} {
		if err := ingressfrontend.CheckHTTPSPort("deployment", errcode.Create, port, pool); (err == nil) != ok {
			t.Errorf("https %d: %v", port, err)
		}
	}
	for port, ok := range map[int]bool{443: false, 8443: true, 22: false} {
		if err := ingressfrontend.CheckTCPPort("session", errcode.Create, port, pool); (err == nil) != ok {
			t.Errorf("tcp %d: %v", port, err)
		}
	}
}
