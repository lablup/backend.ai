package workersession

import (
	"iter"

	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// agentPageGrowth is how many times the size of the page before it a page of agents is.
const agentPageGrowth = 2

// agentPages yields the agents in order, in pages: the first of at most first agents, each next
// one agentPageGrowth times the one before, so the number of pages grows with the logarithm of the
// number of agents.
func agentPages(found []sqlgen.FindAgentsRow, first int) iter.Seq[[]sqlgen.FindAgentsRow] {
	return func(yield func([]sqlgen.FindAgentsRow) bool) {
		for rest, size := found, first; len(rest) > 0; size *= agentPageGrowth {
			size = min(size, len(rest))
			if !yield(rest[:size]) {
				return
			}
			rest = rest[size:]
		}
	}
}
