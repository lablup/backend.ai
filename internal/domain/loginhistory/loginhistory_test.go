package loginhistory_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
)

func TestScopedSearchValidate(t *testing.T) {
	u := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	for name, ids := range map[string][]entity.UserID{"none": nil, "twice": {u, u}} {
		err := loginhistory.ScopedSearchInput{UserIDs: ids}.Validate()
		if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
			t.Errorf("%s: Validate = %v, want InvalidInput", name, err)
		}
	}
	if err := (loginhistory.ScopedSearchInput{UserIDs: []entity.UserID{u}}).Validate(); err != nil {
		t.Errorf("Validate of one user = %v, want nil", err)
	}
}

func TestOnlyTheCreatedAtGroupIsATimeGroup(t *testing.T) {
	for f, want := range map[loginhistory.GroupField]bool{
		loginhistory.GroupResult: false, loginhistory.GroupDomainID: false, loginhistory.GroupUserID: false, loginhistory.GroupCreatedAt: true,
	} {
		if f.IsTime() != want {
			t.Errorf("IsTime(%d) = %v, want %v", f, f.IsTime(), want)
		}
	}
}
