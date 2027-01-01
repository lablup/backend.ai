package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestChatConnectionOrdersAndNestedFilter(t *testing.T) {
	asc, desc := gen.OrderDirectionAsc, gen.OrderDirectionDesc
	got := chatConnectionOrders([]*gen.ChatConnectionOrderBy{{Name: &asc}, {CreatedAt: &desc}, {UpdatedAt: &asc}})
	want := []query.Order[chatconnection.OrderField]{
		{Field: chatconnection.OrderName, Direction: query.Asc},
		{Field: chatconnection.OrderCreatedAt, Direction: query.Desc},
		{Field: chatconnection.OrderUpdatedAt, Direction: query.Asc},
	}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("orders = %+v, want %+v", got, want)
	}
	name := "a"
	f := chatConnectionFilter(gen.ScopedChatConnectionFilter{
		Not: []*gen.ScopedChatConnectionFilter{{Name: &gen.StringFilter{Equals: &name}}},
	})
	if len(f.Not) != 1 || f.Not[0].Name == nil {
		t.Fatalf("filter = %+v", f)
	}
}
