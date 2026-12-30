package entityshare_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func userID() entity.UserID { return entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())) }

func TestCapOfJoinsTheBitsInEitherCase(t *testing.T) {
	got, err := entityshare.CapOf([]string{"READ", "soft_delete"})
	if err != nil || got == nil || *got != rbac.PermissionRead|rbac.PermissionSoftDelete {
		t.Fatalf("CapOf = %v, %v", got, err)
	}
	if got, err := entityshare.CapOf(nil); got != nil || err != nil {
		t.Fatalf("CapOf(nil) = %v, %v, want nil for every operation", got, err)
	}
}

func TestCapOfRejectsAnUnknownName(t *testing.T) {
	_, err := entityshare.CapOf([]string{"write"})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("err = %v, want InvalidInput", err)
	}
}

func TestPermissionsOfAShareWithNoCapIsEmpty(t *testing.T) {
	if got := (entityshare.EntityShare{}).Permissions(); len(got) != 0 {
		t.Fatalf("permissions = %v, want none for every operation", got)
	}
	c := rbac.PermissionRead | rbac.PermissionUpdate
	got := (entityshare.EntityShare{Cap: &c}).Permissions()
	if len(got) != 2 || got[0] != rbac.PermissionRead || got[1] != rbac.PermissionUpdate {
		t.Fatalf("permissions = %v", got)
	}
}

func TestExpiredIsAPendingOfferPastItsTime(t *testing.T) {
	now := time.Unix(100, 0)
	past, future := now.Add(-time.Second), now.Add(time.Second)
	cases := []struct {
		name string
		s    entityshare.EntityShare
		want bool
	}{
		{"pending past", entityshare.EntityShare{Status: entityshare.StatusPending, ExpiresAt: &past}, true},
		{"pending future", entityshare.EntityShare{Status: entityshare.StatusPending, ExpiresAt: &future}, false},
		{"pending no time", entityshare.EntityShare{Status: entityshare.StatusPending}, false},
		{"accepted past", entityshare.EntityShare{Status: entityshare.StatusAccepted, ExpiresAt: &past}, false},
	}
	for _, c := range cases {
		if got := c.s.Expired(now); got != c.want {
			t.Errorf("%s: Expired = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCreateInputNeedsOneRecipient(t *testing.T) {
	target := entity.RuntimeID{Type: "vfolder", UUID: uuid.Must(uuid.NewV7())}
	u := userID()
	email := "a@example.com"
	long := string(make([]byte, entityshare.MaxEmailLength+1))
	cases := []struct {
		name string
		in   entityshare.CreateInput
		ok   bool
	}{
		{"user", entityshare.CreateInput{Target: target, Recipient: entityshare.Recipient{User: &u}}, true},
		{"email", entityshare.CreateInput{Target: target, Recipient: entityshare.Recipient{Email: &email}}, true},
		{"none", entityshare.CreateInput{Target: target}, false},
		{"two", entityshare.CreateInput{Target: target, Recipient: entityshare.Recipient{User: &u, Email: &email}}, false},
		{"long email", entityshare.CreateInput{Target: target, Recipient: entityshare.Recipient{Email: &long}}, false},
		{"no target", entityshare.CreateInput{Recipient: entityshare.Recipient{User: &u}}, false},
	}
	for _, c := range cases {
		if err := c.in.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: Validate = %v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestScopeNeedsAConditionAndNoRepeat(t *testing.T) {
	u := userID()
	if err := (entityshare.Scope{}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("empty scope: %v, want InvalidInput", err)
	}
	if err := (entityshare.Scope{Sharers: []entity.UserID{u, u}}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("repeated sharer: %v, want InvalidInput", err)
	}
	s := entityshare.Scope{Sharers: []entity.UserID{u}, Targets: []entity.RuntimeID{{Type: "vfolder", UUID: uuid.Must(uuid.NewV7())}}}
	if err := s.Validate(); err != nil || len(s.Runtimes()) != 2 {
		t.Fatalf("scope: %v, runtimes %d", err, len(s.Runtimes()))
	}
}

func TestOperationsAreOnTheShareAndTheUser(t *testing.T) {
	if op := entityshare.CreateOperation(); op.EntityType != entityshare.Type() || op.Permission != rbac.PermissionCreate {
		t.Fatalf("create = %+v", op)
	}
	if op := entityshare.WithdrawOperation("revoke_entity_share"); op.Permission != rbac.PermissionSoftDelete {
		t.Fatalf("withdraw = %+v", op)
	}
	if op := entityshare.RespondOperation("accept_entity_share"); op.Permission != rbac.PermissionUpdate {
		t.Fatalf("respond = %+v", op)
	}
	if op := entityshare.MySearchOperation(); op.EntityType != (entity.UserKind{}).Type() || op.Permission != rbac.PermissionRead {
		t.Fatalf("my search = %+v", op)
	}
}

func TestIngressTargetNameNamesTheTargetAndTheAppOrThePort(t *testing.T) {
	app, port := "jupyter", int32(8000)
	for want, got := range map[string]string{
		"s:jupyter": entityshare.IngressTargetName("s", &app, nil),
		"d:8000":    entityshare.IngressTargetName("d", nil, &port),
		"d":         entityshare.IngressTargetName("d", nil, nil),
	} {
		if got != want {
			t.Errorf("IngressTargetName = %q, want %q", got, want)
		}
	}
}
