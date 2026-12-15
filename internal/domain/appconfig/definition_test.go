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

func TestAllowListItemCreateInput(t *testing.T) {
	rank := int32(5)
	cases := map[string]struct {
		in   appconfig.AllowListItemCreateInput
		ok   bool
		rank int32
	}{
		"public default": {appconfig.AllowListItemCreateInput{ScopeType: appconfig.ScopePublic}, true, 100},
		"domain default": {appconfig.AllowListItemCreateInput{ScopeType: appconfig.ScopeDomain}, true, 200},
		"user default":   {appconfig.AllowListItemCreateInput{ScopeType: appconfig.ScopeUser}, true, 300},
		"given rank":     {appconfig.AllowListItemCreateInput{ScopeType: appconfig.ScopeUser, Rank: &rank}, true, 5},
		"unknown scope":  {appconfig.AllowListItemCreateInput{ScopeType: "project"}, false, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := c.in.Validate()
			if (err == nil) != c.ok {
				t.Fatalf("Validate = %v, want ok=%v", err, c.ok)
			}
			if c.ok && c.in.EffectiveRank() != c.rank {
				t.Fatalf("EffectiveRank = %d, want %d", c.in.EffectiveRank(), c.rank)
			}
		})
	}
}
