package idlecheckerstore

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

func TestAnOrderWithoutAnIndexIsRefusedWithItsReason(t *testing.T) {
	in := []query.Order[idlechecker.BindingOrderField]{{Field: idlechecker.BindingOrderCreatedAt}}
	err := refuseOrders(make(search.OrderMap[idlechecker.BindingOrderField]), in, errcode.Search)
	if err == nil || !strings.Contains(err.Error(), "ordering by created_at is not supported until an index exists") {
		t.Fatalf("err = %v", err)
	}
	if err := refuseOrders(make(search.OrderMap[idlechecker.OrderField]), nil, errcode.Search); err != nil {
		t.Fatalf("no order: err = %v", err)
	}
}
