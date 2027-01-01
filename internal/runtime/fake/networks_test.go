package fake_test

import (
	"fmt"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/runtime/contracttest"
	"github.com/lablup/backend.ai/internal/runtime/fake"
)

func TestNetworksContract(t *testing.T) {
	contracttest.Networks(t, func(*testing.T) contracttest.NetworkEnvironment {
		n, unsynced := fake.NewNetworks(), fake.NewNetworks()
		unsynced.SetSynced(false)
		return contracttest.NetworkEnvironment{
			Runtime:  n,
			Unsynced: unsynced,
			Held: func(_ *testing.T, name string) string {
				r, ok := n.Held(name)
				if !ok {
					return ""
				}
				return fmt.Sprintf("%+v", r)
			},
			Writes: func(_ *testing.T, name string) int { return n.Writes(name) },
			Change: func(_ *testing.T, r network.Request) {
				r.AllowedScope = network.AllowedProject
				n.Change(r)
			},
			Settle: func(*testing.T, string) {},
		}
	})
}
