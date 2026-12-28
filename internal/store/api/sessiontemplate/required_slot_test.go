package sessiontemplatestore_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// A template that asks a required slot as 0 is not saved. One saved before the slot was
// required is read, renamed and deleted as before.
func TestTemplateRefusesZeroOfARequiredSlot(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	zero := func(name string) sessiontemplate.CreateInput {
		in := input(name)
		in.KernelGroups[0].ResourceSlots = []sessiontemplate.Slot{{SlotName: "cpu", Quantity: "0"}}
		return in
	}
	setRequired := func(required bool) {
		_, err := e.pool.Exec(t.Context(), `UPDATE resource_slot_types SET required = $1 WHERE slot_name = 'cpu'`, required)
		require.NoError(t, err)
	}
	refused := func(err error) {
		t.Helper()
		var ec *errcode.Error
		require.ErrorAs(t, err, &ec)
		require.Equal(t, errcode.InvalidInput, ec.Kind)
		require.Contains(t, err.Error(), "required resource slot cpu is requested as 0")
	}
	setRequired(false)
	stored, err := e.store.Create(e.admin, zero("stored"))
	require.NoError(t, err)
	setRequired(true)

	_, err = e.store.Create(e.admin, zero("new"))
	refused(err)
	_, err = e.store.Update(e.admin, stored.ID, sessiontemplate.UpdateInput{KernelGroups: zero("x").KernelGroups})
	refused(err)

	_, err = e.store.Get(e.admin, stored.ID)
	require.NoError(t, err)
	_, err = e.store.Update(e.admin, stored.ID, sessiontemplate.UpdateInput{Name: ptr("renamed")})
	require.NoError(t, err)
	_, err = e.store.SoftDelete(e.admin, stored.ID)
	require.NoError(t, err)
}
