package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

func TestRequestNext(t *testing.T) {
	cases := []struct {
		name string
		req  domain.Request
		cur  domain.DesiredState
		want domain.DesiredState
		code string
	}{
		{"delete a ready domain", domain.RequestSoftDelete, domain.DesiredReady, domain.DesiredDeleted, ""},
		{"delete a deleted domain changes nothing", domain.RequestSoftDelete, domain.DesiredDeleted, domain.DesiredDeleted, ""},
		{"delete a purged domain", domain.RequestSoftDelete, domain.DesiredPurged, domain.DesiredPurged, "domain_soft-delete_conflict"},
		{"restore a deleted domain", domain.RequestRestore, domain.DesiredDeleted, domain.DesiredReady, ""},
		{"restore a ready domain changes nothing", domain.RequestRestore, domain.DesiredReady, domain.DesiredReady, ""},
		{"restore a purged domain", domain.RequestRestore, domain.DesiredPurged, domain.DesiredPurged, "domain_restore_conflict"},
		{"purge a deleted domain", domain.RequestPurge, domain.DesiredDeleted, domain.DesiredPurged, ""},
		{"purge a purged domain changes nothing", domain.RequestPurge, domain.DesiredPurged, domain.DesiredPurged, ""},
		{"purge a ready domain", domain.RequestPurge, domain.DesiredReady, domain.DesiredReady, "domain_purge_conflict"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.req.Next(c.cur)
			if c.code != "" {
				wantCode(t, err, c.code)
			} else if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("Next = %s, want %s", got, c.want)
			}
		})
	}
}

func TestCheckUpdatable(t *testing.T) {
	for _, s := range []domain.DesiredState{domain.DesiredReady, domain.DesiredDeleted} {
		if err := domain.CheckUpdatable(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	wantCode(t, domain.CheckUpdatable(domain.DesiredPurged), "domain_update_conflict")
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
	if row.DesiredState != domain.DesiredReady || row.State != domain.StateReady {
		t.Errorf("a new domain is %s and %s", row.DesiredState, row.State)
	}
	if !row.IsActive || row.Status != "active" {
		t.Errorf("legacy columns: is_active = %v, status = %q", row.IsActive, row.Status)
	}
	if string(row.TotalResourceSlots) != "{}" || string(row.AllowedVfolderHosts) != "{}" {
		t.Errorf("json columns = %s, %s", row.TotalResourceSlots, row.AllowedVfolderHosts)
	}
	if row.AllowedDockerRegistries == nil || len(row.AllowedDockerRegistries) != 0 || row.Dotfiles == nil {
		t.Errorf("empty array and bytea must not be nil: %+v", row)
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
	}{
		{domain.CreateOperation(), rbac.Global, rbac.PermissionCreate},
		{domain.GetOperation(), rbac.SingleEntity, rbac.PermissionRead},
		{domain.SearchOperation(), rbac.Global, rbac.PermissionRead},
		{domain.UpdateOperation(), rbac.SingleEntity, rbac.PermissionUpdate},
		{domain.SoftDeleteOperation(), rbac.SingleEntity, rbac.PermissionSoftDelete},
		{domain.RestoreOperation(), rbac.SingleEntity, rbac.PermissionSoftDelete},
		{domain.PurgeOperation(), rbac.SingleEntity, rbac.PermissionHardDelete},
		{domain.PartialBulkUpdateOperation(), rbac.Bulk, rbac.PermissionUpdate},
		{domain.PartialBulkSoftDeleteOperation(), rbac.Bulk, rbac.PermissionSoftDelete},
		{domain.PartialBulkRestoreOperation(), rbac.Bulk, rbac.PermissionSoftDelete},
		{domain.PartialBulkPurgeOperation(), rbac.Bulk, rbac.PermissionHardDelete},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if c.op.EntityType != "domain" || c.op.Shape != c.shape || c.op.Permission != c.perm {
			t.Errorf("%s = %+v", c.op.ActionName, c.op)
		}
		if seen[c.op.ActionName] || c.op.ActionName == "" {
			t.Errorf("action name %q is empty or repeated", c.op.ActionName)
		}
		seen[c.op.ActionName] = true
	}
}
