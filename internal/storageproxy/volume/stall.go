package volume

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// stall counts the rounds of a purge in a row that removed nothing.
type stall struct {
	rounds int
	max    int
}

// note records a round that removed progress entries and returns a Failure with CodePurgeStalled
// when more than max rounds in a row removed none.
func (s *stall) note(progress int, name string) error {
	if progress > 0 {
		s.rounds = 0
		return nil
	}
	if s.rounds++; s.rounds > s.max {
		return Fail(storageproxy.CodePurgeStalled, fmt.Sprintf("%s did not shrink in %d rounds: is a directory of it a mount point?", name, s.rounds), nil)
	}
	return nil
}
