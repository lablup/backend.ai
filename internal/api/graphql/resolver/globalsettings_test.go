package resolver

import (
	"context"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/globalsettings"
)

type fixedGlobalSettings globalsettings.Settings

func (s fixedGlobalSettings) Read(context.Context) (globalsettings.Settings, error) {
	return globalsettings.Settings(s), nil
}

func (s fixedGlobalSettings) Update(_ context.Context, in globalsettings.UpdateInput) (globalsettings.Settings, error) {
	if n, ok := in.MaxAccessTokenLifetimeDays.Get(); ok {
		s.MaxAccessTokenLifetimeDays = n
	}
	return globalsettings.Settings(s), nil
}

func TestUpdateGlobalSettingsPassesTheValuesSent(t *testing.T) {
	r := &Resolver{}
	r.UseGlobalSettings(fixedGlobalSettings{MaxAccessTokenLifetimeDays: 30})
	days := 7
	for _, tc := range []struct {
		input gen.UpdateGlobalSettingsInput
		want  int
	}{
		{gen.UpdateGlobalSettingsInput{MaxAccessTokenLifetimeDays: &days}, 7},
		{gen.UpdateGlobalSettingsInput{}, 30},
	} {
		out, err := (&mutationResolver{r}).UpdateGlobalSettings(t.Context(), tc.input)
		if err != nil {
			t.Fatal(err)
		}
		if out.MaxAccessTokenLifetimeDays != tc.want {
			t.Errorf("maximum = %d, want %d", out.MaxAccessTokenLifetimeDays, tc.want)
		}
	}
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
