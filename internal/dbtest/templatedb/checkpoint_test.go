package templatedb

import (
	"fmt"
	"testing"
)

func TestCheckpointIsTheLongestShorterPrefixOfTheStep(t *testing.T) {
	t.Parallel()
	files := make([]file, 3*checkpointStep)
	for i := range files {
		files[i] = file{name: fmt.Sprintf("%04d_probe.sql", i+1), sql: []byte("SELECT 1;")}
	}
	for n, want := range map[int]int{
		0: 0, 1: 0, checkpointStep: 0,
		checkpointStep + 1: checkpointStep, 2 * checkpointStep: checkpointStep,
		2*checkpointStep + 1: 2 * checkpointStep,
	} {
		base := checkpoint(files[:n])
		if base == nil {
			if want != 0 {
				t.Errorf("checkpoint of %d files is nil, want %d files", n, want)
			}
			continue
		}
		got, err := readMigrations(base)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != want || got[want-1].name != files[want-1].name {
			t.Errorf("checkpoint of %d files has %d files, want the first %d", n, len(got), want)
		}
	}
}
