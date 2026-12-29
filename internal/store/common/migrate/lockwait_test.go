package migrate

import (
	"testing"
	"time"
)

func TestRemainingWait(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		lockWait, waited, want time.Duration
	}{
		"nothing waited":        {time.Hour, 0, time.Hour},
		"the rest":              {time.Hour, 40 * time.Minute, 20 * time.Minute},
		"all waited":            {time.Minute, time.Minute, time.Nanosecond},
		"waited past the limit": {time.Minute, time.Hour, time.Nanosecond},
		"the default of goose":  {0, time.Minute, 4 * time.Minute},
	} {
		if got := remainingWait(c.lockWait, c.waited); got != c.want {
			t.Errorf("%s: remainingWait(%s, %s) = %s, want %s", name, c.lockWait, c.waited, got, c.want)
		}
	}
}
