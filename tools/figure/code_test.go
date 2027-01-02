package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lablup/backend.ai/tools/internal/codemap"
)

func TestCodeFiguresAreDrawnFromTheirData(t *testing.T) {
	drawn, err := drawCode(filepath.Join("..", ".."), codemap.Config)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range drawn {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Errorf("%s is behind its data: run `go run ./tools/figure` (%v)", path, err)
		}
	}
}
