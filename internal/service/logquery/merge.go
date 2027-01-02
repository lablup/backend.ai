package logqueryservice

import (
	"bytes"
	"errors"
	"maps"

	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
)

// answered is what one data source answered and how many of its lines the page took.
type answered struct {
	source datasourceentity.DataSourceID
	result logquery.Result
	taken  int
}

// left reports that the page has not taken every line the store answered.
func (a *answered) left() bool { return a.taken < len(a.result.Lines) }

// merge is the page of the lines of several data sources.
type merge struct {
	scope sessionlog.Scope
	// in is the input as the client sent it: a cursor is of its conditions.
	in sessionlog.Input
	// state is the state of the cursor of the request. Its Positions move with each line taken.
	state   sessionlog.CursorState
	answers []*answered
	limit   int
	// maxBytes is the most bytes of the bodies of a page. A page holds one line or more.
	maxBytes int64
}

// page takes the lines of the answers in the order of the query, each with the cursor that reads
// on after it: the positions of the lines taken so far. A line answered and not taken keeps its
// store at the position before it, so the next page reads it.
func (m *merge) page() (sessionlog.Result, error) {
	var out sessionlog.Result
	state := m.state
	state.Positions = maps.Clone(state.Positions)
	if state.Positions == nil {
		state.Positions = sessionlog.Positions{}
	}
	var size int64
	for len(out.Lines) < m.limit {
		next := m.next()
		if next == nil {
			break
		}
		line := next.result.Lines[next.taken]
		size += int64(len(line.Body))
		if size > m.maxBytes && len(out.Lines) > 0 {
			break
		}
		next.taken++
		state.Positions[next.source] = line.Position
		cursor, err := sessionlog.EncodeCursor(m.scope, m.in, state)
		if err != nil {
			return sessionlog.Result{}, err
		}
		answer := sessionlog.Line{
			Time: line.Time, SessionID: line.SessionID, KernelID: line.KernelID,
			Stream: line.Stream, Body: line.Body, Cursor: cursor,
		}
		// A line of a replica without a session has no session id.
		if line.SessionID.IsZero() && !line.ReplicaGroupID.IsZero() && line.RuntimeID != "" {
			answer.Pod = sessionlog.PodKey{Group: line.ReplicaGroupID, RuntimeID: line.RuntimeID}
		}
		out.Lines = append(out.Lines, answer)
	}
	for _, a := range m.answers {
		out.HasNextPage = out.HasNextPage || a.left() || a.result.More
	}
	return out, nil
}

// next is the answer whose first line not taken comes first, nil when the page ends. The page
// ends too when a store has lines after those it answered and the page took all of them: its
// next line can come before those of the other stores.
func (m *merge) next() *answered {
	var first *answered
	for _, a := range m.answers {
		if !a.left() {
			if a.result.More {
				return nil
			}
			continue
		}
		if first == nil || m.before(a, first) {
			first = a
		}
	}
	return first
}

// before orders the first lines not taken of a and b: by time, and lines of one time by the id of
// their data source, so that newest first is the reverse of oldest first. A line with no time
// comes first in both orders. The lines of one store keep the order of the store.
func (m *merge) before(a, b *answered) bool {
	at, bt := a.result.Lines[a.taken].Time, b.result.Lines[b.taken].Time
	if (at == nil) != (bt == nil) {
		return at == nil
	}
	newest := m.in.Order == logquery.NewestFirst
	if at != nil && !at.Equal(*bt) {
		return at.After(*bt) == newest
	}
	aid, bid := a.source.UUID(), b.source.UUID()
	return (bytes.Compare(aid[:], bid[:]) > 0) == newest
}

// checkAnswer refuses an answer with no line and lines after it, which a page cannot read on.
func checkAnswer(r logquery.Result) error {
	if len(r.Lines) == 0 && r.More {
		return logquery.Failed(errors.New("the log store answered no line and says it has more"))
	}
	return nil
}
