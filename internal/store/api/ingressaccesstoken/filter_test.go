package ingressaccesstokenstore

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// newUnconnected is a Store with no database, for the checks of its search declarations.
func newUnconnected(t *testing.T) *Store {
	t.Helper()
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: &auditLog{}, Positions: writepos.New()},
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFilterColumns(t *testing.T) {
	s := newUnconnected(t)
	id := uuid.Must(uuid.NewV7())
	at := time.Unix(0, 0)
	searchtest.CheckFilterColumns(t, s.spec, s.filters, map[string]searchtest.FilterCase[ingressfrontend.TokenFilter]{
		"ID": {
			Filter: ingressfrontend.TokenFilter{ID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.IngressAccessTokensID, entity.NewFieldID[ingressfrontendid.AccessTokenKind](id)),
		},
		"ExpiresAt": {
			Filter: ingressfrontend.TokenFilter{ExpiresAt: &query.TimeFilter{NotEquals: &at}},
			Want:   search.TimeNullable(schema.IngressAccessTokensExpiresAt, query.TimeFilter{NotEquals: &at}),
		},
		"CreatedAt": {
			Filter: ingressfrontend.TokenFilter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IngressAccessTokensCreatedAt, query.TimeFilter{After: &at}),
		},
		"HasUser": {
			Filter: ingressfrontend.TokenFilter{HasUser: new(true)},
			Want:   search.Not(search.IsNull(schema.IngressAccessTokensUserID)),
		},
	})
}
