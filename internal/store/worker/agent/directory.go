package workeragent

import (
	"context"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/worker/agent/internal/sqlgen"
)

// NodeName returns the node of the agent of the execution environment: the agent name without the
// `<environment>_` prefix. It is false for an agent that is not an agent of the environment.
func (s *Store) NodeName(ctx context.Context, environment entity.ExecutionEnvironmentID, id entity.AgentID) (string, bool, error) {
	row, found, err := db.Optional(s.q.EnvironmentNodeName(ctx, s.pool, sqlgen.EnvironmentNodeNameParams{ID: id, EnvironmentID: environment}))
	if err != nil {
		return "", false, db.TranslateError(err, agent.Type(), errcode.Read)
	}
	if !found {
		return "", false, nil
	}
	node, ok := strings.CutPrefix(row.AgentName, executionenvironment.ClusterAgentName(row.EnvironmentName, ""))
	return node, ok, nil
}

// AgentID returns the agent that stands for the node of the execution environment. It is false
// for a node no agent row has.
func (s *Store) AgentID(ctx context.Context, environment entity.ExecutionEnvironmentID, node string) (entity.AgentID, bool, error) {
	id, found, err := db.Optional(s.q.EnvironmentAgentID(ctx, s.pool, sqlgen.EnvironmentAgentIDParams{EnvironmentID: environment, Node: node}))
	if err != nil {
		return entity.AgentID{}, false, db.TranslateError(err, agent.Type(), errcode.Read)
	}
	return id, found, nil
}
