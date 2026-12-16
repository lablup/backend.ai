package resolver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
)

// mergedOps answers each read with a settings value of its own, so a test sees which read ran.
type mergedOps struct{}

func (mergedOps) ReadMerged(_ context.Context, names []string) ([]appconfig.Merged, error) {
	return []appconfig.Merged{{Name: names[0], Settings: []byte(`{"scope":"merged"}`)}}, nil
}

func (mergedOps) ReadPublic(_ context.Context, names []string) ([]appconfig.Merged, error) {
	return []appconfig.Merged{{Name: names[0], Settings: []byte(`{"scope":"public"}`)}}, nil
}

func TestPublicAppConfigsReadsThePublicFragmentsOnly(t *testing.T) {
	q := &queryResolver{&Resolver{appConfigResolvers: appConfigResolvers{AppConfigs: mergedOps{}}}}
	out, err := q.PublicAppConfigs(t.Context(), gen.GetAppConfigsInput{Names: []string{"theme"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 || out.Items[0].Name != "theme" || string(out.Items[0].Settings.(json.RawMessage)) != `{"scope":"public"}` {
		t.Fatalf("items = %+v, want the public fragments of theme", out.Items)
	}
	mine, err := q.MyAppConfigs(t.Context(), gen.GetAppConfigsInput{Names: []string{"theme"}})
	if err != nil || string(mine.Items[0].Settings.(json.RawMessage)) != `{"scope":"merged"}` {
		t.Fatalf("my configs = %+v, %v", mine, err)
	}
}
