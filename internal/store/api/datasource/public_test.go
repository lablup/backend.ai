package datasourcestore_test

import (
	"context"
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// A field added to DataSource does not reach a signed-in user: PublicDataSource is its own type.
func TestPublicDataSourceHoldsNoSetting(t *testing.T) {
	var names []string
	for field := range reflect.TypeFor[datasource.PublicDataSource]().Fields() {
		names = append(names, field.Name)
	}
	if want := []string{"ID", "Name", "Signal", "IsDefault"}; !slices.Equal(names, want) {
		t.Fatalf("fields = %v, want %v", names, want)
	}
}

// A user with no permission searches the data sources, and a request with no acting user does
// not.
func TestPublicSearchNeedsOnlyASignedInUser(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	if _, err := s.EnsureDefault(t.Context(), bootstrap(t, "http://reader:pa55word@prometheus:9090")); err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithRequestID(context.Background(), "request")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.MustParse("0192a000-0000-7000-8000-000000000001")), Role: rbac.User}
	got, err := s.PublicSearch(requestctx.WithActor(ctx, requestctx.UserActor(u, u)), datasource.PublicSearchInput{})
	if err != nil || got.Total != 1 || len(got.Items) != 1 || got.Items[0].Signal != datasource.SignalMetric || !got.Items[0].IsDefault || got.Items[0].Name == "" {
		t.Fatalf("search = %+v, %v", got, err)
	}
	_, err = s.PublicSearch(t.Context(), datasource.PublicSearchInput{})
	if kind, _ := errcode.KindOf(err); kind != errcode.Unauthorized {
		t.Fatalf("no actor: err = %v", err)
	}
}
