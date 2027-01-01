package resolver

import (
	"context"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/globalsettings"
)

type fixedGlobalSettings globalsettings.Settings

func (s fixedGlobalSettings) Read(context.Context) (globalsettings.Settings, error) {
	return globalsettings.Settings(s), nil
}

func TestGlobalSettingsAnswersTheStoredValues(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	r := &Resolver{}
	r.UseGlobalSettings(fixedGlobalSettings{MaxAccessTokenLifetimeDays: 30, UpdatedAt: at})
	out, err := (&queryResolver{r}).GlobalSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if out.MaxAccessTokenLifetimeDays != 30 || !out.UpdatedAt.Equal(at) {
		t.Fatalf("global settings = %+v, want 30 days at %s", out, at)
	}
}
