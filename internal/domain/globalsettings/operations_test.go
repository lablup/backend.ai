package globalsettings_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/globalsettings"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func TestUpdateInput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		value  patch.Value[int]
		valid  bool
		detail string
	}{
		{"left out", patch.Omit[int](), true, "no value"},
		{"null", patch.Null[int](), false, "max_access_token_lifetime_days=null"},
		{"below", patch.Set(0), false, "max_access_token_lifetime_days=0"},
		{"lowest", patch.Set(1), true, "max_access_token_lifetime_days=1"},
		{"highest", patch.Set(3650), true, "max_access_token_lifetime_days=3650"},
		{"above", patch.Set(3651), false, "max_access_token_lifetime_days=3651"},
	} {
		in := globalsettings.UpdateInput{MaxAccessTokenLifetimeDays: tc.value}
		if err := in.Validate(); (err == nil) != tc.valid || err != nil && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: Validate = %v, want valid %t", tc.name, err, tc.valid)
		}
		if got := in.AuditDetail(); got != tc.detail {
			t.Errorf("%s: AuditDetail = %q, want %q", tc.name, got, tc.detail)
		}
	}
}
