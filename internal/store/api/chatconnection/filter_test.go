package chatconnectionstore

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

func TestFilterColumns(t *testing.T) {
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{
		Pipeline: pipeline.Env{
			Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
			Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New(),
		},
		Secrets: secrets,
	})
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	name := "a"
	at := time.Unix(0, 0)
	searchtest.CheckFilterColumns(t, s.spec, s.filters, map[string]searchtest.FilterCase[chatconnection.Filter]{
		"FieldID": {
			Filter: chatconnection.Filter{FieldID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.ChatConnectionsID, id),
		},
		"Name": {
			Filter: chatconnection.Filter{Name: &query.StringFilter{Equals: &name}},
			Want:   search.Match(schema.ChatConnectionsName, query.StringFilter{Equals: &name}),
		},
		"CreatedAt": {
			Filter: chatconnection.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.ChatConnectionsCreatedAt, query.TimeFilter{After: &at}),
		},
		"UpdatedAt": {
			Filter: chatconnection.Filter{UpdatedAt: &query.TimeFilter{Before: &at}},
			Want:   search.Time(schema.ChatConnectionsUpdatedAt, query.TimeFilter{Before: &at}),
		},
	})
}
