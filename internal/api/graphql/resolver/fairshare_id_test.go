package resolver

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
)

func TestUserFairShareIDRoundTrips(t *testing.T) {
	rg, user, project := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	k, ok := userFairShareKeyOf(encodeUserFairShareID(rg, user, project))
	if !ok || k.ResourceGroupID.UUID() != rg || k.UserID.UUID() != user || k.ProjectID.UUID() != project {
		t.Fatalf("key = %+v, %v, want the three ids", k, ok)
	}
}

func TestUserFairShareKeyOfIgnoresOtherIDs(t *testing.T) {
	for name, id := range map[string]string{
		"not base64": "!!!",
		"a row":      compat.EncodePairID(domainFairShareTypeName, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())),
		"empty":      "",
	} {
		if _, ok := userFairShareKeyOf(id); ok {
			t.Errorf("%s: read as a user fair share", name)
		}
	}
}
