package secretreencrypt_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/secretreencrypt"
)

func TestTallyCountsPerColumnProviderAndKey(t *testing.T) {
	tally := secretreencrypt.NewTally()
	tally.Add("b.secret", secretreencrypt.ProviderPlain, "")
	tally.Add("b.secret", secretreencrypt.ProviderPlain, "")
	tally.Add("a.secret", "config", "v1")
	tally.Add("a.secret", "config", "v1")
	tally.Add("a.secret", "config", "v2")
	tally.Add("a.secret", secretreencrypt.ProviderPlain, "")
	want := []secretreencrypt.KeyCount{
		{Column: "a.secret", Provider: "config", KeyID: "v1", Count: 2},
		{Column: "a.secret", Provider: "config", KeyID: "v2", Count: 1},
		{Column: "a.secret", Provider: secretreencrypt.ProviderPlain, Count: 1},
		{Column: "b.secret", Provider: secretreencrypt.ProviderPlain, Count: 2},
	}
	got := tally.Counts()
	if len(got) != len(want) {
		t.Fatalf("Counts = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Counts[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestTallyOfNothingIsEmpty(t *testing.T) {
	if got := secretreencrypt.NewTally().Counts(); len(got) != 0 {
		t.Fatalf("Counts = %v, want none", got)
	}
}

func TestOperations(t *testing.T) {
	status := secretreencrypt.StatusOperation()
	if status.Permission != rbac.PermissionRead || status.EntityType != secretreencrypt.EntityType || status.ActionName != "read_secret_status" {
		t.Fatalf("StatusOperation = %+v", status)
	}
	re := secretreencrypt.ReencryptOperation()
	if re.Permission != rbac.PermissionUpdate || re.EntityType != secretreencrypt.EntityType || re.ActionName != "reencrypt_secrets" {
		t.Fatalf("ReencryptOperation = %+v", re)
	}
}
