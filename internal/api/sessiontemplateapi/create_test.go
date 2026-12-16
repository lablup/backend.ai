package sessiontemplateapi_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// sessions records the input of the create it receives.
type sessions struct {
	sessionapi.Ops
	got   []session.CreateInput
	calls int
}

func (s *sessions) Create(_ context.Context, in session.CreateInput) (session.Session, error) {
	s.calls++
	s.got = append(s.got, in)
	return session.Session{}, nil
}

// templates answers Get with the template, or with err.
type templates struct {
	tpl sessiontemplate.SessionTemplate
	err error
}

func (t templates) Get(context.Context, entity.SessionTemplateID) (sessiontemplate.SessionTemplate, error) {
	return t.tpl, t.err
}

func readyTemplate() sessiontemplate.SessionTemplate {
	t := template()
	t.State = lifecycle.StateReady
	return t
}

func TestCreateFromATemplateIsTheDirectCreate(t *testing.T) {
	tpl := readyTemplate()
	g := tpl.KernelGroups[0]
	batch, mode := session.KindBatch, session.SingleNode
	direct := session.CreateInput{
		Kind: &batch, ClusterMode: &mode, Tag: ptr("nightly"),
		Batch: &session.BatchInput{StartupCommand: "python train.py"},
		KernelGroups: []session.KernelGroupInput{{
			Role: "main", ReplicaCount: ptr(int32(1)), ImageID: g.ImageID, Shmem: g.Shmem, BootstrapScript: g.BootstrapScript,
			Environ:   []session.EnvironInput{{Key: "A", Value: "1"}},
			Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "2"}, {SlotName: "mem", Quantity: "4096"}},
			Mounts: []session.MountInput{{
				VFolderID: g.Mounts[0].VFolderID, Subpath: ptr("data"), MountDestination: ptr("/home/work/data"), Permission: ptr("ro"),
			}},
		}},
	}
	store := &sessions{}
	ops := sessiontemplateapi.WithTemplates(store, templates{tpl: tpl})
	_, err := ops.Create(t.Context(), session.CreateInput{SessionTemplateID: ptr(uuid.Must(uuid.NewV7()))})
	require.NoError(t, err)
	_, err = ops.Create(t.Context(), direct)
	require.NoError(t, err)
	require.Len(t, store.got, 2)
	require.Equal(t, store.got[1], store.got[0])
	require.Nil(t, store.got[0].SessionTemplateID)
}

func TestCreateWithoutATemplateIsPassedThrough(t *testing.T) {
	store := &sessions{}
	in := session.CreateInput{Tag: ptr("x")}
	_, err := sessiontemplateapi.WithTemplates(store, templates{err: errcode.NewEntity(sessiontemplate.Type(), errcode.Read, errcode.Forbidden)}).Create(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, []session.CreateInput{in}, store.got)
}

func TestCreateFromATemplateTheCallerCannotUse(t *testing.T) {
	id := ptr(uuid.Must(uuid.NewV7()))
	deleted := readyTemplate()
	deleted.State = lifecycle.StateDeleted
	for name, tpl := range map[string]templates{
		"unreadable": {err: errcode.NewEntity(sessiontemplate.Type(), errcode.Read, errcode.Forbidden)},
		"missing":    {err: errcode.NewEntity(sessiontemplate.Type(), errcode.Read, errcode.NotFound)},
		"deleted":    {tpl: deleted},
	} {
		t.Run(name, func(t *testing.T) {
			store := &sessions{}
			_, err := sessiontemplateapi.WithTemplates(store, tpl).Create(t.Context(), session.CreateInput{SessionTemplateID: id})
			require.Error(t, err)
			require.Zero(t, store.calls, "the session store does not run")
		})
	}
}
