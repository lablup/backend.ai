package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCodeFiguresAreDrawnFromTheirData(t *testing.T) {
	drawn, err := drawCode(filepath.Join("..", "..", "docs", "architecture", "code"))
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
