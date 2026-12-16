package storagebackend_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storagebackend"
)

func TestValidateBulkIDs(t *testing.T) {
	a := entity.NewID[entity.StorageBackendKind](uuid.MustParse("00000000-0000-7000-8000-000000000001"))
	b := entity.NewID[entity.StorageBackendKind](uuid.MustParse("00000000-0000-7000-8000-000000000002"))
	if err := storagebackend.ValidateBulkIDs(storagebackend.Type(), []entity.StorageBackendID{}); err == nil {
		t.Error("no id is invalid")
	}
	if err := storagebackend.ValidateBulkIDs(storagebackend.Type(), []entity.StorageBackendID{a, a}); err == nil {
		t.Error("an id twice is invalid")
	}
	if err := storagebackend.ValidateBulkIDs(storagebackend.Type(), []entity.StorageBackendID{a, b}); err != nil {
		t.Errorf("ValidateBulkIDs() = %v", err)
	}
}

func TestTypes(t *testing.T) {
	if storagebackend.Type() == storagebackend.TypeType() {
		t.Error("a backend and a backend type are two entity types")
	}
}
