package containerregistry_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
)

func TestALoginPrintsWithoutItsPassword(t *testing.T) {
	l := containerregistry.Login{Host: "cr.example", Username: "user", Password: "s3cret"}
	j, _ := json.Marshal(l)
	var sb strings.Builder
	slog.New(slog.NewTextHandler(&sb, nil)).Info("m", "login", l)
	for name, got := range map[string]string{
		"%v": fmt.Sprintf("%v", l), "%+v": fmt.Sprintf("%+v", l), "%#v": fmt.Sprintf("%#v", l),
		"%s": fmt.Sprintf("%s", l), "json": string(j), "slog": sb.String(),
	} {
		if strings.Contains(got, "s3cret") || strings.Contains(got, "user") {
			t.Errorf("%s = %q, want no secret", name, got)
		}
		if !strings.Contains(got, "cr.example") {
			t.Errorf("%s = %q, want the host", name, got)
		}
	}
}
