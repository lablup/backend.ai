package standard_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

type bulkOp struct {
	action string
	code   errcode.Operation
	call   func(context.Context, standard.Env, []widgetID) (query.Partial[widgetID, widget], error)
}

// bulkItem is one row of a bulk request. id is set when the row is added.
type bulkItem struct {
	id      widgetID
	name    string
	start   seed
	wantErr error
	row     string
	history []string
}

func TestStandardBulkOperations(t *testing.T) {
	e := newWidgetEnv(t)
	update := bulkOp{action: "partial_bulk_update_widgets", code: errcode.Update, call: func(ctx context.Context, std standard.Env, ids []widgetID) (query.Partial[widgetID, widget], error) {
		items := make([]widgetItem, len(ids))
		for i, id := range ids {
			// Each item has its own input: "new-<position in the request>".
			name := fmt.Sprintf("new-%d", i)
			items[i] = widgetItem{id: id, in: widgetInput{name: &name}}
		}
		return standard.PartialBulkUpdate(ctx, std, widgetRows{}, items)
	}}
	softDelete := bulkOp{action: "partial_bulk_delete_widgets", code: errcode.SoftDelete, call: func(ctx context.Context, std standard.Env, ids []widgetID) (query.Partial[widgetID, widget], error) {
		return standard.PartialBulkSoftDelete(ctx, std, widgetRows{}, ids)
	}}
	restore := bulkOp{action: "partial_bulk_restore_widgets", code: errcode.Restore, call: func(ctx context.Context, std standard.Env, ids []widgetID) (query.Partial[widgetID, widget], error) {
		return standard.PartialBulkRestore(ctx, std, widgetRows{}, ids)
	}}
	purge := bulkOp{action: "partial_bulk_purge_widgets", code: errcode.Purge, call: func(ctx context.Context, std standard.Env, ids []widgetID) (query.Partial[widgetID, widget], error) {
		return standard.PartialBulkPurge(ctx, std, widgetRows{}, ids)
	}}
	ready, deleted := seed{state: "ready"}, seed{state: "deleted"}

	// mixed is the items of one request: two rows that change, one that holds the value
	// already, one in a state the operation refuses, a granted id with no row and a row with no
	// grant. changed is the start of the changing rows, and after the rows of the two.
	mixed := func(changed seed, after [2]string, history []string, held bulkItem, refused bulkItem) []bulkItem {
		ungranted := changed
		ungranted.ungranted = true
		kept := changed.state
		return []bulkItem{
			{name: "first", start: changed, row: after[0], history: history},
			held,
			refused,
			{name: "no row", wantErr: errcode.NotFound, row: "none"},
			{name: "no grant", start: ungranted, wantErr: errcode.Forbidden, row: "old " + kept},
			{name: "second", start: changed, row: after[1], history: history},
		}
	}
	writes := []struct {
		name   string
		op     bulkOp
		items  []bulkItem
		notify int
	}{
		{name: "update", op: update, items: mixed(ready, [2]string{"new-0 ready", "new-5 ready"}, nil,
			bulkItem{name: "same value", start: ready, row: "new-1 ready"},
			bulkItem{name: "purge requested", start: seed{state: "deleted", desired: "purged"}, wantErr: errcode.Conflict, row: "old deleted purged"})},
		{name: "soft delete", op: softDelete, items: mixed(ready, [2]string{"old deleted", "old deleted"}, []string{"state ready>deleted"},
			bulkItem{name: "deleted already", start: deleted, row: "old deleted"},
			bulkItem{name: "purging", start: seed{state: "purging", desired: "purged"}, wantErr: errcode.Conflict, row: "old purging purged"})},
		{name: "restore", op: restore, items: mixed(deleted, [2]string{"old ready", "old ready"}, []string{"state deleted>ready"},
			bulkItem{name: "ready already", start: ready, row: "old ready"},
			bulkItem{name: "purge requested", start: seed{state: "deleted", desired: "purged"}, wantErr: errcode.Conflict, row: "old deleted purged"})},
		{name: "purge", op: purge, notify: 1, items: mixed(deleted, [2]string{"old deleted purged", "old deleted purged"}, []string{"desired_state >purged"},
			bulkItem{name: "requested already", start: seed{state: "deleted", desired: "purged"}, row: "old deleted purged"},
			bulkItem{name: "ready", start: ready, wantErr: errcode.Conflict, row: "old ready"})},
	}

	for _, tt := range writes {
		t.Run(tt.name, func(t *testing.T) {
			// The update of the same value needs the row to hold it.
			ids := make([]widgetID, len(tt.items))
			for i, it := range tt.items {
				ids[i] = e.add(t, it.start)
				tt.items[i].id = ids[i]
				if it.name == "same value" {
					e.exec(t, `UPDATE widgets SET name = 'new-1' WHERE id = $1`, ids[i].UUID())
				}
			}
			// The second pass sends the same request again: the same results and rows, and no new history.
			for pass, notify := range []int{tt.notify, 0} {
				wake := &notified{}
				std := e.std
				std.Wakeup = wake
				res, err := tt.op.call(e.editor, std, ids)
				if err != nil {
					t.Fatal(err)
				}
				checkPartial(t, tt.op.code, tt.items, res)
				for i, it := range tt.items {
					if got := e.stored(t, ids[i]); got != it.row {
						t.Errorf("pass %d, %s: row = %q, want %q", pass, it.name, got, it.row)
					}
					if got := e.transitions(t, ids[i]); !slices.Equal(got, it.history) {
						t.Errorf("pass %d, %s: history = %q, want %q", pass, it.name, got, it.history)
					}
					want := "bulk " + tt.op.action + " " + auditStatus(it.wantErr)
					if got := e.audits(t, ids[i]); len(got) != pass+1 || got[pass] != want {
						t.Errorf("pass %d, %s: audit = %q, want %d of %q", pass, it.name, got, pass+1, want)
					}
				}
				if wake.n != notify {
					t.Errorf("pass %d: notify = %d, want %d", pass, wake.n, notify)
				}
			}
		})
	}

	// Each row could take the request, so only the refusal keeps it as it is.
	for _, tt := range []struct {
		name  string
		op    bulkOp
		start seed
	}{
		{"update", update, ready}, {"soft delete", softDelete, ready}, {"restore", restore, deleted}, {"purge", purge, deleted},
	} {
		t.Run(tt.name+" refused", func(t *testing.T) {
			id := e.add(t, tt.start)
			wake := &notified{}
			std := e.std
			std.Wakeup = wake
			before := e.stored(t, id)

			res, err := tt.op.call(e.reader, std, []widgetID{id})
			if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, errcode.Forbidden) || operationOf(res.Failed[0].Err) != tt.op.code {
				t.Errorf("READ only = %+v, %v, want the item Forbidden", res, err)
			}
			for name, list := range map[string][]widgetID{"a rejected id": {id, {}}, "a repeated id": {id, id}} {
				if _, err := tt.op.call(e.editor, std, list); !errors.Is(err, errcode.InvalidInput) || operationOf(err) != tt.op.code {
					t.Errorf("%s: error = %v, want InvalidInput of %s", name, err, tt.op.code)
				}
			}
			if got := e.stored(t, id); got != before {
				t.Errorf("row = %q, want %q", got, before)
			}
			if got := e.transitions(t, id); len(got) != 0 {
				t.Errorf("history = %q, want none", got)
			}
			if got, want := e.audits(t, id), []string{"bulk " + tt.op.action + " denied"}; !slices.Equal(got, want) {
				t.Errorf("audit = %q, want %q: an invalid list records nothing", got, want)
			}
			if wake.n != 0 {
				t.Errorf("notify = %d, want 0", wake.n)
			}
		})
	}

	t.Run("bulk get", func(t *testing.T) {
		noGrant := ready
		noGrant.ungranted = true
		items := []bulkItem{
			{name: "first", start: ready, row: "old ready"},
			{name: "no grant", start: noGrant, wantErr: errcode.Forbidden},
			{name: "no row", wantErr: errcode.NotFound},
			{name: "second", start: deleted, row: "old deleted"},
		}
		ids := make([]widgetID, len(items))
		for i, it := range items {
			ids[i] = e.add(t, it.start)
			items[i].id = ids[i]
		}
		res, err := standard.BulkGet(e.reader, e.std, widgetRows{}, ids)
		if err != nil {
			t.Fatal(err)
		}
		checkPartial(t, errcode.Read, items, res)
		for name, list := range map[string][]widgetID{"a rejected id": {ids[0], {}}, "a repeated id": {ids[0], ids[0]}} {
			if _, err := standard.BulkGet(e.reader, e.std, widgetRows{}, list); !errors.Is(err, errcode.InvalidInput) || operationOf(err) != errcode.Read {
				t.Errorf("%s: error = %v, want InvalidInput of %s", name, err, errcode.Read)
			}
		}
		if got := e.audits(t, ids[0]); len(got) != 0 {
			t.Errorf("audit of a read = %q, want none", got)
		}
	})
}

// checkPartial checks the successes, in request order, and the failure of each item.
func checkPartial(t *testing.T, code errcode.Operation, items []bulkItem, res query.Partial[widgetID, widget]) {
	t.Helper()
	failed := map[widgetID]error{}
	for _, f := range res.Failed {
		failed[f.ID] = f.Err
	}
	var want, got []string
	for _, it := range items {
		if !errors.Is(failed[it.id], it.wantErr) {
			t.Errorf("%s: error = %v, want %v", it.name, failed[it.id], it.wantErr)
		}
		if err := failed[it.id]; err != nil && operationOf(err) != code {
			t.Errorf("%s: operation of %v = %q, want %q", it.name, err, operationOf(err), code)
		}
		if it.wantErr == nil {
			want = append(want, it.row)
		}
	}
	for _, w := range res.Successes {
		got = append(got, join(w))
	}
	if !slices.Equal(got, want) {
		t.Errorf("successes = %q, want %q", got, want)
	}
}
