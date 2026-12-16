package storagenamespace_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
)

func TestCreateInputValidate(t *testing.T) {
	if err := (storagenamespace.CreateInput{Namespace: "models"}).Validate(); err != nil {
		t.Errorf("Validate() = %v", err)
	}
	long := storagenamespace.CreateInput{Namespace: strings.Repeat("x", storagenamespace.MaxNamespaceLength+1)}
	if err := long.Validate(); err == nil {
		t.Error("a namespace over the limit is invalid")
	}
}

func TestFilterIsEmpty(t *testing.T) {
	if !(storagenamespace.Filter{}).IsEmpty() {
		t.Error("the zero filter sets no condition")
	}
	if (storagenamespace.Filter{Not: []storagenamespace.Filter{{}}}).IsEmpty() {
		t.Error("a nested filter is a condition")
	}
}

func TestValidateBulkIDs(t *testing.T) {
	a := entity.NewID[entity.StorageNamespaceKind](mustUUID())
	if err := storagenamespace.ValidateBulkIDs(errcode.Purge, nil); err == nil {
		t.Error("no id is invalid")
	}
	if err := storagenamespace.ValidateBulkIDs(errcode.Purge, []entity.StorageNamespaceID{a, a}); err == nil {
		t.Error("an id twice is invalid")
	}
	if err := storagenamespace.ValidateBulkIDs(errcode.Purge, []entity.StorageNamespaceID{a}); err != nil {
		t.Errorf("ValidateBulkIDs() = %v", err)
	}
}

func mustUUID() uuid.UUID { return uuid.MustParse("00000000-0000-7000-8000-000000000001") }
