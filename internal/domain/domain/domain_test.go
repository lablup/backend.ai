package domain_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

func TestTransitions(t *testing.T) {
	cases := []struct {
		name string
		got  lifecycle.Transition
		to   lifecycle.DesiredState
		op   rbac.Operation
	}{
		{"soft delete", domain.SoftDeleteTransition(), lifecycle.DesiredDeleted, domain.SoftDeleteOperation()},
		{"restore", domain.RestoreTransition(), lifecycle.DesiredReady, domain.RestoreOperation()},
		{"purge", domain.PurgeTransition(), lifecycle.DesiredPurged, domain.PurgeOperation()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.got.To != c.to || c.got.Operation != c.op {
				t.Errorf("transition = %+v, want to %s and operation %s", c.got, c.to, c.op.ActionName)
			}
		})
	}
}

func TestLifecycleNamesTheDomain(t *testing.T) {
	wantCode(t, domain.Lifecycle().Move(lifecycle.DesiredPurged, lifecycle.DesiredReady), "domain_restore_conflict")
}

func TestCheckUpdatable(t *testing.T) {
	for _, s := range []lifecycle.DesiredState{lifecycle.DesiredReady, lifecycle.DesiredDeleted} {
		if err := domain.CheckUpdatable(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	wantCode(t, domain.CheckUpdatable(lifecycle.DesiredPurged), "domain_update_conflict")
}

func TestCreateInput(t *testing.T) {
	long := func(n int) *string { s := strings.Repeat("가", n); return &s }
	cases := []struct {
		name string
		desc *string
		code string
	}{
		{"no description", nil, ""},
		{"empty description", new(""), ""},
		{"512 characters", long(domain.MaxDescriptionLength), ""},
		{"513 characters", long(domain.MaxDescriptionLength + 1), "domain_create_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := domain.CreateInput{Name: "d", Description: c.desc}.Validate()
			if c.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			wantCode(t, err, c.code)
		})
	}
}

func TestCreateRowFillsTheColumnsTheAPIDoesNotTake(t *testing.T) {
	row := domain.CreateInput{Name: "team", Description: new("d")}.Row()
	if row.Name != "team" || row.Description == nil || *row.Description != "d" {
		t.Errorf("row = %+v", row)
	}
	if row.DesiredState != lifecycle.DesiredReady || row.State != domain.StateReady {
		t.Errorf("a new domain is %s and %s", row.DesiredState, row.State)
	}
}

func TestUpdateInput(t *testing.T) {
	tooLong := strings.Repeat("a", domain.MaxDescriptionLength+1)
	cases := []struct {
		name  string
		in    domain.UpdateInput
		empty bool
		code  string
	}{
		{"nothing", domain.UpdateInput{}, true, ""},
		{"name", domain.UpdateInput{Name: patch.Set(entity.DomainName("n"))}, false, ""},
		{"name null", domain.UpdateInput{Name: patch.Null[entity.DomainName]()}, false, "domain_update_bad-request"},
		{"description", domain.UpdateInput{Description: patch.Set("d")}, false, ""},
		{"description null clears", domain.UpdateInput{Description: patch.Null[string]()}, false, ""},
		{"description over the limit", domain.UpdateInput{Description: patch.Set(tooLong)}, false, "domain_update_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.in.IsEmpty(); got != c.empty {
				t.Errorf("IsEmpty = %v, want %v", got, c.empty)
			}
			err := c.in.Validate()
			if c.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			wantCode(t, err, c.code)
		})
	}
}

func TestValidateBulkIDs(t *testing.T) {
	ids := func(n int) []entity.DomainID {
		out := make([]entity.DomainID, n)
		for i := range out {
			out[i] = entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
		}
		return out
	}
	dup := ids(2)
	dup = append(dup, dup[0])
	cases := []struct {
		name string
		ids  []entity.DomainID
		bad  bool
	}{
		{"none", nil, true},
		{"one", ids(1), false},
		{"the maximum", ids(domain.MaxBulkItems), false},
		{"over the maximum", ids(domain.MaxBulkItems + 1), true},
		{"a repeated id", dup, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := domain.ValidateBulkIDs(errcode.SoftDelete, c.ids)
			if !c.bad {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			wantCode(t, err, "domain_soft-delete_bad-request")
		})
	}
}

func TestOperations(t *testing.T) {
	cases := []struct {
		op    rbac.Operation
		shape rbac.Shape
		perm  rbac.Permission
		verb  string
		code  errcode.Operation
	}{
		{domain.CreateOperation(), rbac.Global, rbac.PermissionCreate, "create_", errcode.Create},
		{domain.GetOperation(), rbac.SingleEntity, rbac.PermissionRead, "get_", errcode.Read},
		{domain.SearchOperation(), rbac.Global, rbac.PermissionRead, "search_", errcode.Search},
		{domain.UpdateOperation(), rbac.SingleEntity, rbac.PermissionUpdate, "update_", errcode.Update},
		{domain.SoftDeleteOperation(), rbac.SingleEntity, rbac.PermissionSoftDelete, "delete_", errcode.SoftDelete},
		{domain.RestoreOperation(), rbac.SingleEntity, rbac.PermissionSoftDelete, "restore_", errcode.Restore},
		{domain.PurgeOperation(), rbac.SingleEntity, rbac.PermissionHardDelete, "purge_", errcode.Purge},
		{domain.PartialBulkUpdateOperation(), rbac.Bulk, rbac.PermissionUpdate, "partial_bulk_update_", errcode.Update},
		{domain.PartialBulkSoftDeleteOperation(), rbac.Bulk, rbac.PermissionSoftDelete, "partial_bulk_delete_", errcode.SoftDelete},
		{domain.PartialBulkRestoreOperation(), rbac.Bulk, rbac.PermissionSoftDelete, "partial_bulk_restore_", errcode.Restore},
		{domain.PartialBulkPurgeOperation(), rbac.Bulk, rbac.PermissionHardDelete, "partial_bulk_purge_", errcode.Purge},
	}
	format := regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)
	seen := map[string]bool{}
	for _, c := range cases {
		if c.op.EntityType != "domain" || c.op.Shape != c.shape || c.op.Permission != c.perm {
			t.Errorf("%s = %+v", c.op.ActionName, c.op)
		}
		name := c.op.ActionName
		if !format.MatchString(name) || strings.HasPrefix(name, "global_") || strings.HasPrefix(name, "admin_") || strings.HasPrefix(name, "scoped_") {
			t.Errorf("action name %q has a wrong format", name)
		}
		if !strings.HasPrefix(name, c.verb) {
			t.Errorf("action name %q does not start with %q", name, c.verb)
		}
		if c.op.ErrOperation != c.code {
			t.Errorf("%s ErrOperation = %q, want %q", name, c.op.ErrOperation, c.code)
		}
		if seen[c.op.ActionName] || c.op.ActionName == "" {
			t.Errorf("action name %q is empty or repeated", c.op.ActionName)
		}
		seen[c.op.ActionName] = true
	}
}
