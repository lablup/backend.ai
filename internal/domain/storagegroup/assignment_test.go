package storagegroup_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
)

func TestValidateAssignments(t *testing.T) {
	group := entity.NewID[entity.StorageGroupKind](uuid.Must(uuid.NewV7()))
	policy := entity.NewID[entity.StoragePolicyKind](uuid.Must(uuid.NewV7()))
	many := make([]storagegroup.AssignmentInput, storagegroup.MaxAssignments+1)
	for i := range many {
		many[i] = storagegroup.AssignmentInput{StorageGroupID: entity.NewID[entity.StorageGroupKind](uuid.Must(uuid.NewV7())), StoragePolicyID: &policy}
	}
	cases := []struct {
		name  string
		items []storagegroup.AssignmentInput
		ok    bool
	}{
		{"empty list", nil, true},
		{"one with a policy", []storagegroup.AssignmentInput{{StorageGroupID: group, StoragePolicyID: &policy}}, true},
		{"neither policy nor profile", []storagegroup.AssignmentInput{{StorageGroupID: group}}, false},
		{"a group twice", []storagegroup.AssignmentInput{{StorageGroupID: group, StoragePolicyID: &policy}, {StorageGroupID: group, StoragePolicyID: &policy}}, false},
		{"over the limit", many, false},
	}
	for _, c := range cases {
		err := storagegroup.ValidateAssignments(c.items)
		if c.ok && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.ok && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want InvalidInput", c.name, err)
		}
	}
}
