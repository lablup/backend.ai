package historystore_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The READ of a session, held by a role of the project that owns it, is what reads its history.
func TestTheReadOfASessionReadsItsHistory(t *testing.T) {
	e := newEnv(t)
	project := entity.RuntimeID{Type: entity.ProjectKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	session := history.Target{Type: entity.SessionKind{}.Type(), ID: uuid.Must(uuid.NewV7())}
	node := func(id entity.RuntimeID) uuid.UUID {
		n := e.one(t, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, string(id.Type), id.UUID)
		e.exec(t, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false)`, n)
		e.exec(t, `INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`, n)
		return n
	}
	owner := node(project)
	e.exec(t, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false)`, owner, node(session.Runtime()))
	record := e.insert(t, row{target: session})

	reader, other := userCtx(rbac.User), userCtx(rbac.User)
	e.grant(t, userOf(reader), project, session.Type)
	// A role of the project that reads something else gives no read of the history.
	e.grant(t, userOf(other), project, entity.VFolderKind{}.Type())

	cursor, err := e.store.ScopedCursorSearch(reader, []history.Target{session}, history.CursorSearchInput{})
	if err != nil || !slices.Equal(ids(cursor), []uuid.UUID{record}) {
		t.Fatalf("reader, cursor search = %v, %v", ids(cursor), err)
	}
	page, err := e.store.ScopedSearch(reader, []history.Target{session}, history.SearchInput{})
	if err != nil || page.Total != 1 {
		t.Fatalf("reader, offset search = %+v, %v", page, err)
	}
	_, err = e.store.ScopedCursorSearch(other, []history.Target{session}, history.CursorSearchInput{})
	wantCode(t, err, "session_search_bad-request")
	_, err = e.store.ScopedSearch(other, []history.Target{session}, history.SearchInput{})
	wantCode(t, err, "session_search_bad-request")
}
