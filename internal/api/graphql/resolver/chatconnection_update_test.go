package resolver

import (
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
)

func TestChatConnectionUpdateInputKeepsLeftOutNullAndSetApart(t *testing.T) {
	key := "HIDDEN-KEY"
	left := chatConnectionUpdateInput(gen.UpdateChatConnectionInput{})
	null := chatConnectionUpdateInput(gen.UpdateChatConnectionInput{
		APIKey: graphql.OmittableOf[*string](nil), Model: graphql.OmittableOf[*string](nil),
	})
	set := chatConnectionUpdateInput(gen.UpdateChatConnectionInput{APIKey: graphql.OmittableOf(&key)})
	if !left.APIKey.IsOmitted() || !left.Model.IsOmitted() || !null.APIKey.IsNull() || !null.Model.IsNull() {
		t.Errorf("left out = %+v, null = %+v", left, null)
	}
	if got, ok := set.APIKey.Get(); !ok || string(*got) != key || !set.Model.IsOmitted() {
		t.Errorf("set = %+v", set)
	}
}
