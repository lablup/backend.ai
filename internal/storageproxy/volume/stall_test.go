package volume

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

func TestStallFailsAfterTheRoundsWithoutProgress(t *testing.T) {
	s := stall{max: 2}
	for i, progress := range []int{0, 0, 5, 0, 0} {
		if err := s.note(progress, "x"); err != nil {
			t.Fatalf("round %d: %v, want the count to restart after a round with progress", i, err)
		}
	}
	err := s.note(0, "x")
	var f *Failure
	if !errors.As(err, &f) || f.Code != storageproxy.CodePurgeStalled {
		t.Errorf("note() = %v, want a failure with %s", err, storageproxy.CodePurgeStalled)
	}
}
