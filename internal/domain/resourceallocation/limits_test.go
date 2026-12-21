package resourceallocation_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
)

func TestCheckUsable(t *testing.T) {
	all := resourceallocation.UsabilityFacts{
		GroupExists: true, GroupActive: true, AssignedToProject: true, AssignedToDomain: true, ProjectMember: true, UserExists: true,
	}
	with := func(edit func(*resourceallocation.UsabilityFacts)) resourceallocation.UsabilityFacts {
		f := all
		edit(&f)
		return f
	}
	cases := []struct {
		name     string
		facts    resourceallocation.UsabilityFacts
		usable   bool
		notFound bool
	}{
		{"all facts true", all, true, false},
		{"the group does not exist", with(func(f *resourceallocation.UsabilityFacts) { f.GroupExists = false }), false, true},
		{"the user does not exist", with(func(f *resourceallocation.UsabilityFacts) { f.UserExists = false }), false, true},
		{"the group is not active", with(func(f *resourceallocation.UsabilityFacts) { f.GroupActive = false }), false, false},
		{"not assigned to the project", with(func(f *resourceallocation.UsabilityFacts) { f.AssignedToProject = false }), false, false},
		{"not assigned to the domain", with(func(f *resourceallocation.UsabilityFacts) { f.AssignedToDomain = false }), false, false},
		{"not a member of the project", with(func(f *resourceallocation.UsabilityFacts) { f.ProjectMember = false }), false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := resourceallocation.CheckUsable(c.facts)
			if c.notFound != errors.Is(err, errcode.NotFound) || (err != nil) != c.notFound {
				t.Fatalf("CheckUsable error = %v, want not found: %v", err, c.notFound)
			}
			if got != c.usable {
				t.Errorf("CheckUsable = %v, want %v", got, c.usable)
			}
		})
	}
}
