package standard_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

type singleOp struct {
	action string
	code   errcode.Operation
	call   func(context.Context, standard.Env, widgetID) (widget, error)
}

func updateOp(name *string) singleOp {
	return singleOp{action: "update_widget", code: errcode.Update, call: func(ctx context.Context, std standard.Env, id widgetID) (widget, error) {
		return standard.Update(ctx, std, widgetRows{}, widgetItem{id: id, in: widgetInput{name: name}})
	}}
}

func TestStandardSingleOperations(t *testing.T) {
	e := newWidgetEnv(t)
	newName, oldName, noName := "new", "old", ""
	get := singleOp{code: errcode.Read, call: func(ctx context.Context, std standard.Env, id widgetID) (widget, error) {
		return standard.Get(ctx, std, widgetRows{}, id)
	}}
	softDelete := singleOp{action: "delete_widget", code: errcode.SoftDelete, call: func(ctx context.Context, std standard.Env, id widgetID) (widget, error) {
		return standard.SoftDelete(ctx, std, widgetRows{}, id)
	}}
	restore := singleOp{action: "restore_widget", code: errcode.Restore, call: func(ctx context.Context, std standard.Env, id widgetID) (widget, error) {
		return standard.Restore(ctx, std, widgetRows{}, id)
	}}
	purge := singleOp{action: "purge_widget", code: errcode.Purge, call: func(ctx context.Context, std standard.Env, id widgetID) (widget, error) {
		return standard.Purge(ctx, std, widgetRows{}, id)
	}}
	ready, deleted := seed{state: "ready"}, seed{state: "deleted"}
	requested := seed{state: "deleted", desired: "purged"}

	tests := []struct {
		name    string
		op      singleOp
		as      context.Context
		start   seed
		times   int
		wantErr error
		row     string
		history []string
		notify  int
	}{
		{name: "get", op: get, as: e.reader, start: ready, row: "old ready"},
		{name: "get a deleted row", op: get, as: e.reader, start: deleted, row: "old deleted"},
		{name: "get with no grant", op: get, as: e.stranger, start: ready, wantErr: errcode.Forbidden, row: "old ready"},
		{name: "get a missing row", op: get, as: e.editor, wantErr: errcode.NotFound, row: "none"},

		{name: "update", op: updateOp(&newName), as: e.editor, start: ready, row: "new ready"},
		{name: "update to the same value", op: updateOp(&oldName), as: e.editor, start: ready, row: "old ready"},
		{name: "update with no field", op: updateOp(nil), as: e.editor, start: ready, row: "old ready"},
		{name: "update with no field of a deleted row", op: updateOp(nil), as: e.editor, start: deleted, row: "old deleted"},
		{name: "update with no field after a purge request", op: updateOp(nil), as: e.editor, start: requested, wantErr: errcode.Conflict, row: "old deleted purged"},
		{name: "update with no field of a missing row", op: updateOp(nil), as: e.editor, wantErr: errcode.NotFound, row: "none"},
		{name: "update with an invalid input", op: updateOp(&noName), as: e.editor, start: ready, wantErr: errcode.InvalidInput, row: "old ready"},
		{name: "update of a deleted row", op: updateOp(&newName), as: e.editor, start: deleted, row: "new deleted"},
		{name: "update after a purge request", op: updateOp(&newName), as: e.editor, start: requested, wantErr: errcode.Conflict, row: "old deleted purged"},
		{name: "update of a purging row", op: updateOp(&newName), as: e.editor, start: seed{state: "purging", desired: "purged"}, wantErr: errcode.Conflict, row: "old purging purged"},
		{name: "update of a missing row", op: updateOp(&newName), as: e.editor, wantErr: errcode.NotFound, row: "none"},
		{name: "update with READ only", op: updateOp(&newName), as: e.reader, start: ready, wantErr: errcode.Forbidden, row: "old ready"},

		{name: "soft delete", op: softDelete, as: e.editor, start: ready, row: "old deleted", history: []string{"state ready>deleted"}},
		{name: "soft delete twice", op: softDelete, as: e.editor, start: ready, times: 2, row: "old deleted", history: []string{"state ready>deleted"}},
		{name: "soft delete of a purging row", op: softDelete, as: e.editor, start: seed{state: "purging", desired: "purged"}, wantErr: errcode.Conflict, row: "old purging purged"},
		{name: "soft delete after a purge request", op: softDelete, as: e.editor, start: requested, wantErr: errcode.Conflict, row: "old deleted purged"},
		{name: "soft delete of a missing row", op: softDelete, as: e.editor, wantErr: errcode.NotFound, row: "none"},
		{name: "soft delete with READ only", op: softDelete, as: e.reader, start: ready, wantErr: errcode.Forbidden, row: "old ready"},

		{name: "restore", op: restore, as: e.editor, start: deleted, row: "old ready", history: []string{"state deleted>ready"}},
		{name: "restore twice", op: restore, as: e.editor, start: deleted, times: 2, row: "old ready", history: []string{"state deleted>ready"}},
		{name: "restore after a purge request", op: restore, as: e.editor, start: requested, wantErr: errcode.Conflict, row: "old deleted purged"},
		{name: "restore of a missing row", op: restore, as: e.editor, wantErr: errcode.NotFound, row: "none"},
		{name: "restore with READ only", op: restore, as: e.reader, start: deleted, wantErr: errcode.Forbidden, row: "old deleted"},

		{name: "purge", op: purge, as: e.editor, start: deleted, row: "old deleted purged", history: []string{"desired_state >purged"}, notify: 1},
		{name: "purge twice", op: purge, as: e.editor, start: deleted, times: 2, row: "old deleted purged", history: []string{"desired_state >purged"}, notify: 1},
		{name: "purge of a ready row", op: purge, as: e.editor, start: ready, wantErr: errcode.Conflict, row: "old ready"},
		{name: "purge of a missing row", op: purge, as: e.editor, wantErr: errcode.NotFound, row: "none"},
		{name: "purge with READ only", op: purge, as: e.reader, start: deleted, wantErr: errcode.Forbidden, row: "old deleted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := e.add(t, tt.start)
			wake := &notified{}
			std := e.std
			std.Wakeup = wake

			var wantAudits []string
			for range max(tt.times, 1) {
				got, err := tt.op.call(tt.as, std, id)
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if err != nil && operationOf(err) != tt.op.code {
					t.Errorf("operation of %v = %q, want %q", err, operationOf(err), tt.op.code)
				}
				if tt.wantErr == nil {
					if s := e.stored(t, id); s != join(got) {
						t.Errorf("returned %q, stored %q", join(got), s)
					}
				}
				if tt.op.action != "" {
					wantAudits = append(wantAudits, "single_entity "+tt.op.action+" "+auditStatus(err))
				}
			}
			if got := e.stored(t, id); got != tt.row {
				t.Errorf("row = %q, want %q", got, tt.row)
			}
			if got := e.transitions(t, id); !slices.Equal(got, tt.history) {
				t.Errorf("history = %q, want %q", got, tt.history)
			}
			if got := e.audits(t, id); !slices.Equal(got, wantAudits) {
				t.Errorf("audit = %q, want %q", got, wantAudits)
			}
			if wake.n != tt.notify {
				t.Errorf("notify = %d, want %d", wake.n, tt.notify)
			}
		})
	}
}

// join is a widget in the form of widgetEnv.stored.
func join(w widget) string {
	s := w.Name + " " + w.State
	if w.Desired != "" {
		s += " " + w.Desired
	}
	return s
}
