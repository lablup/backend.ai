package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/buildinfo"
)

func TestManagerVersionAnswersTheBuildInfo(t *testing.T) {
	r := &Resolver{}
	r.UseManager(buildinfo.Info{Version: "v2-1.2.3", Commit: "abc123"})
	out, err := (&queryResolver{r}).ManagerVersion(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if out.Version != "v2-1.2.3" || out.Commit != "abc123" {
		t.Fatalf("version = %+v, want v2-1.2.3 and abc123", out)
	}
}
