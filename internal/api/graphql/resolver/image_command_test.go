package resolver

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/image"
)

func TestImageNodeTellsAnUnknownAnEmptyAndASetCommandApart(t *testing.T) {
	// gqlgen answers a nil list as null and an empty one as [].
	for _, list := range [][]string{nil, {}, {"run"}} {
		node := imageNode(image.Image{Entrypoint: list, Cmd: list})
		for _, got := range [][]string{node.Entrypoint, node.Cmd} {
			if (got == nil) != (list == nil) || !slices.Equal(got, list) {
				t.Errorf("list = %#v, want %#v", got, list)
			}
		}
	}
}
