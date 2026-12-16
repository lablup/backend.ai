package sessiontemplate_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

func main() sessiontemplate.KernelGroup {
	return sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 1}
}

func create(groups ...sessiontemplate.KernelGroup) sessiontemplate.CreateInput {
	return sessiontemplate.CreateInput{
		Name: "t", SessionType: sessiontemplate.SessionInteractive, ClusterMode: sessiontemplate.ClusterSingleNode, KernelGroups: groups,
	}
}

func TestCreateValidate(t *testing.T) {
	perm := "x"
	neg := int64(-1)
	for name, tc := range map[string]struct {
		in sessiontemplate.CreateInput
		ok bool
	}{
		"minimal":    {create(main()), true},
		"empty name": {func() sessiontemplate.CreateInput { in := create(main()); in.Name = ""; return in }(), false},
		"long name": {func() sessiontemplate.CreateInput {
			in := create(main())
			in.Name = strings.Repeat("a", 129)
			return in
		}(), false},
		"bad type":       {func() sessiontemplate.CreateInput { in := create(main()); in.SessionType = "x"; return in }(), false},
		"bad cluster":    {func() sessiontemplate.CreateInput { in := create(main()); in.ClusterMode = "x"; return in }(), false},
		"no group":       {create(), false},
		"no main":        {create(sessiontemplate.KernelGroup{Role: "sub", ReplicaCount: 1}), false},
		"main twice":     {create(main(), main()), false},
		"main two":       {create(sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 2}), false},
		"sub three":      {create(main(), sessiontemplate.KernelGroup{Role: "sub", ReplicaCount: 3}), true},
		"zero replica":   {create(main(), sessiontemplate.KernelGroup{Role: "sub"}), false},
		"bad role":       {create(main(), sessiontemplate.KernelGroup{Role: "Sub", ReplicaCount: 1}), false},
		"negative shmem": {create(sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 1, Shmem: &neg}), false},
		"bad env key":    {create(sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 1, Environ: []sessiontemplate.Environ{{Key: "1a"}}}), false},
		"env twice":      {create(sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 1, Environ: []sessiontemplate.Environ{{Key: "A"}, {Key: "A"}}}), false},
		"bad quantity":   {create(sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 1, ResourceSlots: []sessiontemplate.Slot{{SlotName: "cpu", Quantity: "x"}}}), false},
		"decimal slot":   {create(sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 1, ResourceSlots: []sessiontemplate.Slot{{SlotName: "cpu", Quantity: "0.5"}}}), true},
		"mount twice":    {create(sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 1, Mounts: []sessiontemplate.Mount{{MountDestination: "/a"}, {MountDestination: "/a"}}}), false},
		"relative mount": {create(sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 1, Mounts: []sessiontemplate.Mount{{MountDestination: "a"}}}), false},
		"bad mount perm": {create(sessiontemplate.KernelGroup{Role: "main", ReplicaCount: 1, Mounts: []sessiontemplate.Mount{{MountDestination: "/a", Permission: &perm}}}), false},
		"long tag": {func() sessiontemplate.CreateInput {
			in := create(main())
			in.Tag = ptr(strings.Repeat("a", 65))
			return in
		}(), false},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.in.Validate()
			if tc.ok {
				require.NoError(t, err)
				return
			}
			var e *errcode.Error
			require.ErrorAs(t, err, &e)
			require.Equal(t, errcode.InvalidInput, e.Kind)
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestUpdateIsEmpty(t *testing.T) {
	require.True(t, sessiontemplate.UpdateInput{}.IsEmpty())
	require.False(t, sessiontemplate.UpdateInput{Name: ptr("x")}.IsEmpty())
	require.False(t, sessiontemplate.UpdateInput{SetAgents: true}.IsEmpty())
}

func TestValidateBulkIDs(t *testing.T) {
	a := entity.NewID[entity.SessionTemplateKind](uuid.Must(uuid.NewV7()))
	require.Error(t, sessiontemplate.ValidateBulkIDs(errcode.Update, nil))
	require.Error(t, sessiontemplate.ValidateBulkIDs(errcode.Update, []entity.SessionTemplateID{a, a}))
	require.NoError(t, sessiontemplate.ValidateBulkIDs(errcode.Update, []entity.SessionTemplateID{a}))
}

func TestReservedMountDestination(t *testing.T) {
	cases := map[string]bool{
		"/home/work":              true,
		"/home/work/.ssh":         true,
		"/home/work/.ssh/keys":    true,
		"/home/work/.bashrc":      true,
		"/home/work/.zsh_profile": true,
		"/home/work/data":         false,
		"data":                    false,
		".jupyter":                true,
		"/etc":                    true,
		"/etc/hosts":              true,
		"/home":                   true,
		"/data":                   false,
		"/mnt/data":               true,
		"/workspace/data":         false,
	}
	for dest, want := range cases {
		if got := sessiontemplate.ReservedMountDestination(dest); got != want {
			t.Errorf("ReservedMountDestination(%q) = %v, want %v", dest, got, want)
		}
	}
}
