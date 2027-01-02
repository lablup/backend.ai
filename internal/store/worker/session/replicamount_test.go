package workersession

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/session"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

func TestContainerMountOfAUserDirectory(t *testing.T) {
	t.Parallel()
	for userDirectory, want := range map[bool]container.MountKind{true: container.MountUserDirectory, false: container.MountVFolder} {
		got := containerMount(session.MountInput{}, sqlgen.ListReplicaMountPlacesRow{UserDirectory: userDirectory})
		if got.Kind != want {
			t.Errorf("user directory %v: kind = %s, want %s", userDirectory, got.Kind, want)
		}
	}
}
