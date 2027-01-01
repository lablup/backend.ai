package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/sessionlogapi"
)

// sessionLogResolvers is the part of the Resolver the session log queries read.
type sessionLogResolvers struct {
	// SessionLogs runs the queries of session logs.
	SessionLogs sessionlogapi.Runner
}

func (*sessionLogResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}

// UseSessionLogs gives the resolver the Runner of the session log queries.
func (r *Resolver) UseSessionLogs(run sessionlogapi.Runner) { r.SessionLogs = run }
