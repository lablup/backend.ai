package resolver

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/sessionlogapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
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

func sessionLogScope(s gen.SessionLogScope) (sessionlog.Scope, error) {
	return sessionlogapi.ScopeIDs{
		Session: s.SessionID, Deployment: s.DeploymentID, User: s.UserID, Project: s.ProjectID, Domain: s.DomainID,
	}.Scope()
}

// sessionLogArgs are the condition and page arguments of a session log query.
type sessionLogArgs struct {
	since, until *time.Time
	kernelIDs    []uuid.UUID
	replicaIDs   []uuid.UUID
	stream       *gen.SessionLogStream
	contains     *string
	order        *gen.SessionLogOrder
	first        *int
	after        *string
}

// input leaves the defaults and the checks to the domain and the service.
func (a sessionLogArgs) input() sessionlog.Input {
	in := sessionlog.Input{Limit: a.first, Filter: logquery.Filter{Since: a.since, Until: a.until}}
	for _, id := range a.kernelIDs {
		in.Filter.Kernels = append(in.Filter.Kernels, entity.NewFieldID[entity.KernelKind](id))
	}
	for _, id := range a.replicaIDs {
		in.Replicas = append(in.Replicas, entity.NewID[deploymententity.ReplicaKind](id))
	}
	if a.stream != nil {
		in.Filter.Stream = logquery.Stream(strings.ToLower(string(*a.stream)))
	}
	if a.contains != nil {
		in.Filter.Contains = *a.contains
	}
	if a.order != nil {
		in.Order = logquery.Order(strings.ToLower(string(*a.order)))
	}
	if a.after != nil {
		in.Cursor = *a.after
	}
	return in
}

func sessionLogConnection(res sessionlog.Result) *gen.SessionLogConnection {
	out := &gen.SessionLogConnection{
		Edges:    make([]*gen.SessionLogEdge, 0, len(res.Lines)),
		PageInfo: &gen.PageInfo{HasNextPage: res.HasNextPage},
	}
	for _, l := range res.Lines {
		out.Edges = append(out.Edges, &gen.SessionLogEdge{Cursor: lineCursor(l), Node: sessionLogLine(l)})
	}
	if n := len(res.Lines); n > 0 {
		out.PageInfo.StartCursor = lineCursor(res.Lines[0])
		out.PageInfo.EndCursor = lineCursor(res.Lines[n-1])
	}
	return out
}

// lineCursor is the cursor of l, nil for a line no query reads on from.
func lineCursor(l sessionlog.Line) *string {
	if l.Cursor == "" {
		return nil
	}
	return &l.Cursor
}

func sessionLogLine(l sessionlog.Line) *gen.SessionLog {
	out := &gen.SessionLog{Time: l.Time, Body: l.Body}
	// A line of a replica without a session has neither id.
	if !l.SessionID.IsZero() {
		out.SessionID = new(l.SessionID.UUID())
	}
	if l.KernelID.UUID() != uuid.Nil {
		out.KernelID = new(l.KernelID.UUID())
	}
	if !l.ReplicaID.IsZero() {
		out.ReplicaID = new(l.ReplicaID.UUID())
	}
	if l.Stream != "" {
		s := gen.SessionLogStream(strings.ToUpper(string(l.Stream)))
		out.Stream = &s
	}
	return out
}
