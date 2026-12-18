package resourceopts_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

func TestShmem(t *testing.T) {
	for raw, want := range map[string]int64{`{"shmem": "64m"}`: 64 << 20, `{"shmem": 1024}`: 1024, `{"shmem": "1.5GiB"}`: 3 << 29} {
		got, err := resourceopts.Shmem([]byte(raw))
		if err != nil || got == nil || *got != want {
			t.Errorf("Shmem(%s) = %v, %v, want %d", raw, got, err, want)
		}
	}
	for _, raw := range []string{``, `null`, `{}`} {
		if got, err := resourceopts.Shmem([]byte(raw)); err != nil || got != nil {
			t.Errorf("Shmem(%q) = %v, %v, want none", raw, got, err)
		}
	}
	for _, raw := range []string{`{"swap": "1g"}`, `{"shmem": "much"}`, `{"shmem": "0"}`, `{"shmem": "0.5"}`, `{"shmem": "1.3k"}`, `{"shmem": "99999999999p"}`, `{"shmem": true}`, `[1]`} {
		if got, err := resourceopts.Shmem([]byte(raw)); err == nil {
			t.Errorf("Shmem(%s) = %d, want an error", raw, *got)
		}
	}
}
