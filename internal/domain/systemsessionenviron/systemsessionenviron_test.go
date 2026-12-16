package systemsessionenviron_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
)

func TestKeyIsAnEnvironmentVariableName(t *testing.T) {
	for _, key := range []string{"A", "_A1", "BACKENDAI_SESSION_ID"} {
		if err := systemsessionenviron.ValidateKey(errcode.Create, key); err != nil {
			t.Errorf("%q: %v", key, err)
		}
	}
	for _, key := range []string{"", "1A", "A-B", "A B", strings.Repeat("A", systemsessionenviron.MaxKeyLength+1)} {
		if err := systemsessionenviron.ValidateKey(errcode.Create, key); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%q: %v, want invalid input", key, err)
		}
	}
}

func TestCreateInputNeedsAScopeAndAValueSource(t *testing.T) {
	ok := systemsessionenviron.CreateInput{ScopeType: systemsessionenviron.ScopeDomain, ScopeID: uuid.Must(uuid.NewV7()), Key: "K", ValueSource: systemsessionenviron.SourceUserEmail}
	if err := ok.Validate(); err != nil {
		t.Fatalf("a valid input: %v", err)
	}
	bad := map[string]systemsessionenviron.CreateInput{
		"public scope":  {ScopeType: systemsessionenviron.ScopePublic, Key: "K", ValueSource: systemsessionenviron.SourceUserEmail},
		"no scope id":   {ScopeType: systemsessionenviron.ScopeProject, Key: "K", ValueSource: systemsessionenviron.SourceUserEmail},
		"access key":    {ScopeType: systemsessionenviron.ScopeDomain, ScopeID: ok.ScopeID, Key: "K", ValueSource: "access_key"},
		"unknown scope": {ScopeType: "user", ScopeID: ok.ScopeID, Key: "K", ValueSource: systemsessionenviron.SourceUserEmail},
	}
	for name, in := range bad {
		if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
}

func TestValueSourcesAreNine(t *testing.T) {
	if got := len(systemsessionenviron.ValueSources()); got != 9 {
		t.Fatalf("%d value sources, want 9", got)
	}
}

func TestHasStateLooksIntoNestedFilters(t *testing.T) {
	ready := lifecycle.StateReady
	f := systemsessionenviron.Filter{Or: []systemsessionenviron.Filter{{State: &query.EnumFilter[lifecycle.State]{Equals: &ready}}}}
	if !f.HasState() {
		t.Error("a nested state condition was not found")
	}
	if (systemsessionenviron.Filter{}).HasState() {
		t.Error("an empty filter has a state condition")
	}
}
