package appconfig_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestDefinitionCreateInputValidate(t *testing.T) {
	cases := map[string]struct {
		name string
		ok   bool
	}{
		"one character":  {"a", true},
		"at the limit":   {strings.Repeat("a", appconfig.MaxNameLength), true},
		"empty":          {"", false},
		"over the limit": {strings.Repeat("a", appconfig.MaxNameLength+1), false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := appconfig.DefinitionCreateInput{Name: c.name}.Validate()
			if (err == nil) != c.ok {
				t.Fatalf("Validate(%q) = %v, want ok=%v", c.name, err, c.ok)
			}
		})
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := func() entity.AppConfigDefinitionID {
		return entity.NewID[entity.AppConfigDefinitionKind](uuid.Must(uuid.NewV7()))
	}
	typ := appconfig.DefinitionType()
	if err := appconfig.ValidateBulkIDs(typ, errcode.Purge, []entity.AppConfigDefinitionID{id(), id()}); err != nil {
		t.Fatalf("two ids: %v", err)
	}
	if err := appconfig.ValidateBulkIDs(typ, errcode.Purge, []entity.AppConfigDefinitionID{}); err == nil {
		t.Fatal("no id must be rejected")
	}
	same := id()
	if err := appconfig.ValidateBulkIDs(typ, errcode.Purge, []entity.AppConfigDefinitionID{same, same}); err == nil {
		t.Fatal("a repeated id must be rejected")
	}
	many := make([]entity.AppConfigDefinitionID, appconfig.MaxBulkItems+1)
	for i := range many {
		many[i] = id()
	}
	if err := appconfig.ValidateBulkIDs(typ, errcode.Purge, many); err == nil {
		t.Fatal("over the limit must be rejected")
	}
}
