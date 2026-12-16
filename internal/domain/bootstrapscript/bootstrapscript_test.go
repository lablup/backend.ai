package bootstrapscript_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestNormalizeTurnsLineBreaksToLFAndTrims(t *testing.T) {
	for in, want := range map[string]string{
		"a\r\nb":            "a\nb",
		"a\rb":              "a\nb",
		"  \n echo a\r\n\n": "echo a",
		"":                  "",
		"a\n\nb":            "a\n\nb",
	} {
		if got := bootstrapscript.Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScriptLengthIsCountedInCharactersAfterNormalizing(t *testing.T) {
	atLimit := strings.Repeat("가", bootstrapscript.MaxScriptLength)
	if _, err := bootstrapscript.NormalizeScript(errcode.Create, atLimit); err != nil {
		t.Errorf("a script at the limit: %v", err)
	}
	if _, err := bootstrapscript.NormalizeScript(errcode.Create, atLimit+"a"); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a script over the limit: %v, want invalid input", err)
	}
	padded := "  " + atLimit + "\r\n"
	if got, err := bootstrapscript.NormalizeScript(errcode.Create, padded); err != nil || got != atLimit {
		t.Errorf("a script at the limit with padding: %d characters, %v; want it trimmed to the limit", len([]rune(got)), err)
	}
}

func TestDefaultPurgeIsAConflict(t *testing.T) {
	if err := bootstrapscript.DefaultPurge(); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("DefaultPurge = %v, want conflict", err)
	}
}

func TestOperationsAreOfTheOwnerUser(t *testing.T) {
	for _, op := range []struct {
		name, entityType string
	}{
		{"create", string(bootstrapscript.CreateOperation().EntityType)},
		{"get", string(bootstrapscript.GetOperation().EntityType)},
		{"purge", string(bootstrapscript.PurgeOperation().EntityType)},
		{"scoped search", string(bootstrapscript.ScopedSearchOperation().EntityType)},
	} {
		if op.entityType != "user" {
			t.Errorf("%s is decided on %q, want user", op.name, op.entityType)
		}
	}
}
