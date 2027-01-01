package logqueryservice

import (
	"bytes"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
)

// storedPage is the page of the stored output of the kernels of one session. The time range of
// the input does not apply, as no line has a time.
type storedPage struct {
	scope sessionlog.Scope
	// in is the input as the client sent it: a cursor is of its conditions.
	in sessionlog.Input
	// after is the position of the cursor of the request, nil when it has none.
	after *sessionlog.StoredPosition
	logs  []sessionlog.StoredLog
	limit int
	// maxBytes is the most bytes of the bodies of a page. A page holds one line or more.
	maxBytes int64
}

// storedLine is one line of the stored output of a kernel.
type storedLine struct {
	at   sessionlog.StoredPosition
	body []byte
}

func (p *storedPage) page() (sessionlog.Result, error) {
	var none, out sessionlog.Result
	if p.in.Filter.Stream != "" {
		return none, sessionlog.Invalid("the stored log of the session has no stream: leave the stream out")
	}
	// A cursor of the log stores has no stored position.
	if p.in.Cursor != "" && p.after == nil {
		return none, invalidCursor()
	}
	lines, err := p.unread()
	if err != nil {
		return none, err
	}
	contains := []byte(p.in.Filter.Contains)
	var size int64
	for _, line := range lines {
		if !bytes.Contains(line.body, contains) {
			continue
		}
		body := strings.ToValidUTF8(string(line.body), "\uFFFD")
		size += int64(len(body))
		if len(out.Lines) == p.limit || (size > p.maxBytes && len(out.Lines) > 0) {
			out.HasNextPage = true
			break
		}
		cursor, err := sessionlog.EncodeCursor(p.scope, p.in, sessionlog.CursorState{Stored: &line.at})
		if err != nil {
			return none, err
		}
		out.Lines = append(out.Lines, sessionlog.Line{
			SessionID: entity.NewID[entity.SessionKind](p.scope.ID), KernelID: line.at.Kernel,
			Body: body, Cursor: cursor,
		})
	}
	return out, nil
}

// unread are the lines after the position of the cursor in the order of the query. A position
// that is of no line is not valid, as a client can change it.
func (p *storedPage) unread() ([]storedLine, error) {
	var lines []storedLine
	for _, log := range p.logs {
		for i, body := range splitLines(log.Content) {
			lines = append(lines, storedLine{at: sessionlog.StoredPosition{Kernel: log.Kernel, Line: i}, body: body})
		}
	}
	if p.in.Order == logquery.NewestFirst {
		slices.Reverse(lines)
	}
	if p.after == nil {
		return lines, nil
	}
	i := slices.IndexFunc(lines, func(l storedLine) bool { return l.at == *p.after })
	if i < 0 {
		return nil, invalidCursor()
	}
	return lines[i+1:], nil
}

// splitLines splits an output on newlines. The empty piece after the last newline is no line.
func splitLines(content []byte) [][]byte {
	if len(content) == 0 {
		return nil
	}
	return bytes.Split(bytes.TrimSuffix(content, []byte("\n")), []byte("\n"))
}

func invalidCursor() error { return sessionlog.Invalid("the cursor is not valid") }
