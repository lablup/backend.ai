package loginfailure_test

import (
	"net/netip"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
)

func TestACredentialKeyMayCarryTheUserTheNameBelongsTo(t *testing.T) {
	ip := netip.MustParseAddr("192.0.2.1")
	k := loginfailure.CredentialKey("corp", "uid-1", ip)
	if err := k.Validate(); err != nil {
		t.Fatal(err)
	}
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	withUser := k.WithUser(user)
	if err := withUser.Validate(); err != nil || withUser.UserID != user || withUser.Kind != loginfailure.KindCredential {
		t.Fatalf("key = %+v, err %v", withUser, err)
	}
}
