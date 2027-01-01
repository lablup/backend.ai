package project_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

func TestPersonalProjectIsNotDeletedAlone(t *testing.T) {
	wantCode(t, project.CheckSoftDelete(project.KindPersonal), "project_soft-delete_conflict")
	for _, k := range []project.Kind{project.KindGeneral, project.KindModelStore} {
		if err := project.CheckSoftDelete(k); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
	}
}

func TestPurgeRequestOfAPersonalProjectWithAnOwnerIsAConflict(t *testing.T) {
	wantCode(t, project.CheckPurgeRequest(project.KindPersonal, true), "project_purge_conflict")
	if err := project.CheckPurgeRequest(project.KindPersonal, false); err != nil {
		t.Fatal(err)
	}
	if err := project.CheckPurgeRequest(project.KindGeneral, true); err != nil {
		t.Fatal(err)
	}
}

func TestJoinAndLeave(t *testing.T) {
	if err := project.CheckJoin(errcode.Update, project.KindGeneral, lifecycle.StateReady); err != nil {
		t.Fatal(err)
	}
	wantCode(t, project.CheckJoin(errcode.Update, project.KindGeneral, lifecycle.StateDeleted), "project_update_conflict")
	wantCode(t, project.CheckJoin(errcode.Update, project.KindPersonal, lifecycle.StateReady), "project_update_conflict")
	wantCode(t, project.CheckJoin(errcode.Create, project.KindPersonal, lifecycle.StateReady), "project_create_conflict")
	wantCode(t, project.CheckLeave(project.KindModelStore), "project_update_conflict")
	if err := project.CheckLeave(project.KindGeneral); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyASuperadminSetsAPolicy(t *testing.T) {
	if err := project.CheckPolicyAccess(errcode.Update, rbac.Superadmin, true); err != nil {
		t.Fatal(err)
	}
	if err := project.CheckPolicyAccess(errcode.Update, rbac.User, false); err != nil {
		t.Fatal(err)
	}
	wantCode(t, project.CheckPolicyAccess(errcode.Update, rbac.User, true), "project_update_forbidden")
}

func TestPersonalName(t *testing.T) {
	cases := []struct {
		username string
		attempt  int
		want     string
	}{
		{"alice", 0, "alice"},
		{"a b@c", 0, "a-b-c"},
		{"alice", 2, "alice-2"},
	}
	for _, c := range cases {
		if got := project.PersonalName(c.username, c.attempt); got != c.want {
			t.Fatalf("PersonalName(%q, %d) = %q, want %q", c.username, c.attempt, got, c.want)
		}
	}
	long := strings.Repeat("x", 200)
	if got := project.PersonalName(long, 3); len(got) != project.MaxPersonalNameBase+2 || !strings.HasSuffix(got, "-3") {
		t.Fatalf("long name = %q", got)
	}
}

func TestCreateInputTakesGeneralAndModelStore(t *testing.T) {
	for _, tc := range []struct {
		in   *project.Kind
		want project.Kind
	}{
		{nil, project.KindGeneral},
		{new(project.KindGeneral), project.KindGeneral},
		{new(project.KindModelStore), project.KindModelStore},
	} {
		c := project.CreateInput{Name: "p", Type: tc.in}
		if err := c.Validate(); err != nil || *c.WithDefaults().Type != tc.want {
			t.Errorf("type %v: defaults = %q, err = %v, want %q", tc.in, *c.WithDefaults().Type, err, tc.want)
		}
	}
	for _, k := range []project.Kind{project.KindPersonal, "other", ""} {
		wantCode(t, project.CreateInput{Name: "p", Type: &k}.Validate(), "project_create_bad-request")
	}
}
