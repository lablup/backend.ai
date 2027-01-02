//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
)

// A plain user that is in one project of two reads that project and is refused the other one: the
// read, the update and the list of its users.
func TestRoleCrossProject(t *testing.T) {
	runProjectScenario(t, "role.cross-project", func(t *testing.T, s *Scenario, protocol Protocol) {
		var me struct {
			ID       string `json:"id"`
			DomainID string `json:"domain_id"`
		}
		route := Route{Method: http.MethodGet, Path: "/v2/users/my"}
		if err := s.CallAsUser(t, PhaseSetup).REST(t.Context(), route, nil, &me); err != nil {
			t.Fatal(err)
		}
		joined := createReadyProject(t, s, me.DomainID)
		other := createReadyProject(t, s, me.DomainID)
		// Registered after the projects, so that the user leaves before they are purged.
		Cleanup(t, func(ctx context.Context) error {
			_, err := newProjectAPI(s, PhaseCleanup, ProtocolREST).leave(ctx, joined, me.ID)
			return err
		})
		changed, err := newProjectAPI(s, PhaseSetup, ProtocolREST).join(t.Context(), joined, me.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(changed, []string{me.ID}) {
			t.Fatalf("users the join changed = %q, want %q", changed, me.ID)
		}
		before := readProject(t, newProjectAPI(s, PhaseSetup, protocol), other)
		user := projectAPI{c: s.CallAsUser(t, PhaseScenario), protocol: protocol}

		// The read and the user list of the own project answer, so that their refusals below are
		// those of the other project. A member may not update either project.
		if got := readProject(t, user, joined); got.ID != joined {
			t.Fatalf("project = %+v, want the id %q", got, joined)
		}
		if got := readProjectMembers(t, user, joined); !slices.Contains(got, me.ID) {
			t.Fatalf("users of the own project = %q, want %q in them", got, me.ID)
		}

		_, err = user.read(t.Context(), other)
		expectForbidden(t, protocol, err, "project_read_forbidden")
		err = user.update(t.Context(), other, newProjectValues(s, ""))
		expectForbidden(t, protocol, err, "project_update_forbidden")
		// A scoped search refuses a scope the caller may not read, it does not answer an empty page.
		_, err = user.members(t.Context(), other)
		expectForbidden(t, protocol, err, "user_search_forbidden")

		if got := readProject(t, newProjectAPI(s, PhaseScenario, protocol), other); got != before {
			t.Errorf("project after the refused update = %+v, want %+v", got, before)
		}
	})
}

// expectForbidden fails the test unless err is the refusal of the code. GraphQL answers it with
// the status 200.
func expectForbidden(t *testing.T, protocol Protocol, err error, code string) {
	t.Helper()
	status := http.StatusForbidden
	if protocol == ProtocolGraphQL {
		status = http.StatusOK
	}
	refused, ok := errors.AsType[*CallError](err)
	if !ok || refused.Status != status || !slices.Equal(refused.Codes, []string{code}) {
		t.Errorf("error = %v, want the status %d and the code %q", err, status, code)
	}
}
