package loginsession_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
)

func user() entity.UserID { return entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())) }

func session() entity.LoginSessionID {
	return entity.NewFieldID[entity.LoginSessionKind](uuid.Must(uuid.NewV7()))
}

func TestScopedSearchValidate(t *testing.T) {
	u := user()
	tooMany := make([]entity.UserID, loginsession.MaxScopes+1)
	for i := range tooMany {
		tooMany[i] = user()
	}
	for name, ids := range map[string][]entity.UserID{"none": nil, "over the limit": tooMany, "twice": {u, u}} {
		err := loginsession.ScopedSearchInput{UserIDs: ids}.Validate()
		if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
			t.Errorf("%s: Validate = %v, want InvalidInput", name, err)
		}
	}
	if err := (loginsession.ScopedSearchInput{UserIDs: []entity.UserID{u, user()}}).Validate(); err != nil {
		t.Errorf("Validate of two users = %v, want nil", err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	s := session()
	tooMany := make([]entity.LoginSessionID, loginsession.MaxBulkItems+1)
	for i := range tooMany {
		tooMany[i] = session()
	}
	for name, ids := range map[string][]entity.LoginSessionID{"none": nil, "over the limit": tooMany, "twice": {s, s}} {
		if kind, _ := errcode.KindOf(loginsession.ValidateBulkIDs(ids)); kind != errcode.InvalidInput {
			t.Errorf("%s: want InvalidInput", name)
		}
	}
	if err := loginsession.ValidateBulkIDs([]entity.LoginSessionID{s, session()}); err != nil {
		t.Errorf("two sessions = %v, want nil", err)
	}
}

func TestTheOperationsAreOnTheUser(t *testing.T) {
	userType := entity.UserKind{}.Type()
	for name, got := range map[string]entity.Type{
		"scoped search": loginsession.ScopedSearchOperation().EntityType,
		"revoke":        loginsession.RevokeOperation().EntityType,
		"bulk revoke":   loginsession.BulkRevokeOperation().EntityType,
		"revoke user":   loginsession.RevokeUserOperation().EntityType,
	} {
		if got != userType {
			t.Errorf("%s asks the permission on %s, want the user", name, got)
		}
	}
}
