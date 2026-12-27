package recipe_test

import (
	"fmt"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func TestASelectInputHasABoundedNumberOfOptions(t *testing.T) {
	for _, n := range []int{100, 101} {
		options := make([]string, n)
		for i := range options {
			options[i] = fmt.Sprint(i)
		}
		in := textInput("a", "A")
		in.Type, in.Options = recipe.InputSelect, options
		r := revision(t)
		r.Inputs = []recipe.Input{in}
		if err := r.Check(); (err == nil) != (n <= 100) {
			t.Errorf("%d options: %v", n, err)
		}
	}
}
