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

func TestConflictsNameTheDomain(t *testing.T) {
	c := domain.Conflicts()
	wantCode(t, c.Restore(), "domain_restore_conflict")
	wantCode(t, c.SoftDelete(), "domain_soft-delete_conflict")
	wantCode(t, c.Purge(), "domain_purge_conflict")
}

func TestCheckUpdatable(t *testing.T) {
	cases := []struct {
		name    string
		state   lifecycle.State
		desired lifecycle.DesiredState
		code    string
	}{
		{"ready", lifecycle.StateReady, lifecycle.NoRequest, ""},
		{"deleted", lifecycle.StateDeleted, lifecycle.NoRequest, ""},
		{"purge requested", lifecycle.StateDeleted, lifecycle.DesiredPurged, "domain_update_conflict"},
		{"purging", lifecycle.StatePurging, lifecycle.DesiredPurged, "domain_update_conflict"},
		{"purging without a request", lifecycle.StatePurging, lifecycle.NoRequest, "domain_update_conflict"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := domain.CheckUpdatable(c.state, c.desired)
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
	if row.State != lifecycle.StateReady {
		t.Errorf("a new domain is %s", row.State)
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

func TestValidateRegistryRelations(t *testing.T) {
	pair := func() domain.RegistryRelation {
		return domain.RegistryRelation{
			DomainID:   entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())),
			RegistryID: entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7())),
		}
	}
	pairs := func(n int) []domain.RegistryRelation {
		out := make([]domain.RegistryRelation, n)
		for i := range out {
			out[i] = pair()
		}
		return out
	}
	first := pair()
	sameDomain := domain.RegistryRelation{DomainID: first.DomainID, RegistryID: pair().RegistryID}
	cases := []struct {
		name  string
		items []domain.RegistryRelation
		bad   bool
	}{
		{"none", nil, true},
		{"one", pairs(1), false},
		{"the maximum", pairs(domain.MaxBulkItems), false},
		{"over the maximum", pairs(domain.MaxBulkItems + 1), true},
		{"a repeated pair", []domain.RegistryRelation{first, pair(), first}, true},
		{"a domain with two registries", []domain.RegistryRelation{first, sameDomain}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := domain.ValidateRegistryRelations(errcode.Create, c.items)
			if !c.bad {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			wantCode(t, err, "domain_create_bad-request")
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
		op   rbac.Operation
		perm rbac.Permission
		verb string
		code errcode.Operation
	}{
		{domain.CreateOperation().Operation, rbac.PermissionCreate, "create_", errcode.Create},
		{domain.GetOperation().Operation, rbac.PermissionRead, "get_", errcode.Read},
		{domain.BulkGetOperation().Operation, rbac.PermissionRead, "bulk_get_", errcode.Read},
		{domain.SearchOperation().Operation, rbac.PermissionRead, "search_", errcode.Search},
		{domain.UpdateOperation().Operation, rbac.PermissionUpdate, "update_", errcode.Update},
		{domain.SoftDeleteOperation().Operation, rbac.PermissionSoftDelete, "delete_", errcode.SoftDelete},
		{domain.RestoreOperation().Operation, rbac.PermissionSoftDelete, "restore_", errcode.Restore},
		{domain.PurgeOperation().Operation, rbac.PermissionHardDelete, "purge_", errcode.Purge},
		{domain.PartialBulkUpdateOperation().Operation, rbac.PermissionUpdate, "partial_bulk_update_", errcode.Update},
		{domain.PartialBulkSoftDeleteOperation().Operation, rbac.PermissionSoftDelete, "partial_bulk_delete_", errcode.SoftDelete},
		{domain.PartialBulkRestoreOperation().Operation, rbac.PermissionSoftDelete, "partial_bulk_restore_", errcode.Restore},
		{domain.PartialBulkPurgeOperation().Operation, rbac.PermissionHardDelete, "partial_bulk_purge_", errcode.Purge},
		{domain.PartialBulkLinkRegistriesOperation().Operation, rbac.PermissionCreate, "partial_bulk_link_", errcode.Create},
		{domain.PartialBulkUnlinkRegistriesOperation().Operation, rbac.PermissionSoftDelete, "partial_bulk_unlink_", errcode.Purge},
	}
	format := regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)
	seen := map[string]bool{}
	for _, c := range cases {
		if c.op.EntityType != "domain" || c.op.Permission != c.perm {
			t.Errorf("%s = %+v", c.op.ActionName, c.op)
		}
		name := c.op.ActionName
		if !format.MatchString(name) || strings.HasPrefix(name, "global_") || strings.HasPrefix(name, "admin_") || strings.HasPrefix(name, "scoped_") {
			t.Errorf("action name %q has a wrong format", name)
		}
		if !strings.HasPrefix(name, c.verb) {
			t.Errorf("action name %q does not start with %q", name, c.verb)
		}
		if c.op.CodeOperation != c.code {
			t.Errorf("%s CodeOperation = %q, want %q", name, c.op.CodeOperation, c.code)
		}
		if seen[c.op.ActionName] || c.op.ActionName == "" {
			t.Errorf("action name %q is empty or repeated", c.op.ActionName)
		}
		seen[c.op.ActionName] = true
	}
}
