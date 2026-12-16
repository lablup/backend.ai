package storagepolicyapi_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/storagepolicyapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
)

func TestPermissionNamesRoundTrip(t *testing.T) {
	for _, p := range storagepolicy.Permissions() {
		got, err := storagepolicyapi.ParsePermission(errcode.Create, storagepolicyapi.PermissionName(p))
		if err != nil || got != p {
			t.Errorf("%s: %q, %v", p, got, err)
		}
	}
	if _, err := storagepolicyapi.ParsePermission(errcode.Create, "no_such"); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an unknown name = %v, want InvalidInput", err)
	}
}

func TestScopesNeedOne(t *testing.T) {
	if _, err := storagepolicyapi.Scopes(nil, nil, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("no scope = %v, want InvalidInput", err)
	}
	got, err := storagepolicyapi.Scopes([]uuid.UUID{uuid.Must(uuid.NewV7())}, nil, []uuid.UUID{uuid.Must(uuid.NewV7())})
	if err != nil || len(got) != 2 {
		t.Fatalf("Scopes = %v, %v", got, err)
	}
}
