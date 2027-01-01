package logqueryservice

import (
	"bytes"
	"iter"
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
	for line := range lines {
		// A terminal ends a line with \r\n.
		text := bytes.TrimSuffix(line.body, []byte("\r"))
		if !bytes.Contains(text, contains) {
			continue
		}
		if len(out.Lines) == p.limit {
			out.HasNextPage = true
			break
		}
		body := strings.ToValidUTF8(string(text), "\uFFFD")
		size += int64(len(body))
		if size > p.maxBytes && len(out.Lines) > 0 {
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

// unread are the lines after the position of the cursor in the order of the query, read from the
// bytes of the outputs one at a time. A position that is of no line is not valid, as a client can
// change it.
func (p *storedPage) unread() (iter.Seq[storedLine], error) {
	backward := p.in.Order == logquery.NewestFirst
	logs := slices.Clone(p.logs)
	if backward {
		slices.Reverse(logs)
	}
	after := p.after
	if after != nil {
		i := slices.IndexFunc(logs, func(l sessionlog.StoredLog) bool { return l.Kernel == after.Kernel })
		if i < 0 || after.Line < 0 || after.Line >= countLines(logs[i].Content) {
			return nil, invalidCursor()
		}
		logs = logs[i:]
	}
	return func(yield func(storedLine) bool) {
		for _, log := range logs {
			for n, body := range splitLines(log.Content, backward) {
				at := sessionlog.StoredPosition{Kernel: log.Kernel, Line: n}
				// The lines of the kernel of the cursor up to its line were read.
				read := after != nil && after.Kernel == log.Kernel &&
					(backward && n >= after.Line || !backward && n <= after.Line)
				if !read && !yield(storedLine{at: at, body: body}) {
					return
				}
			}
		}
	}, nil
}

// countLines is the number of lines of an output. The empty piece after the last newline is no
// line.
func countLines(content []byte) int {
	if len(content) == 0 {
		return 0
	}
	return bytes.Count(bytes.TrimSuffix(content, []byte("\n")), []byte("\n")) + 1
}

// splitLines are the lines of an output with their numbers from 0, split on newlines, from the
// first one or, backward, from the last one.
func splitLines(content []byte, backward bool) iter.Seq2[int, []byte] {
	return func(yield func(int, []byte) bool) {
		if len(content) == 0 {
			return
		}
		rest := bytes.TrimSuffix(content, []byte("\n"))
		if backward {
			for n := countLines(content) - 1; ; n-- {
				i := bytes.LastIndexByte(rest, '\n')
				if !yield(n, rest[i+1:]) || i < 0 {
					return
				}
				rest = rest[:i]
			}
		}
		for n := 0; ; n++ {
			line, next, found := bytes.Cut(rest, []byte("\n"))
			if !yield(n, line) || !found {
				return
			}
			rest = next
		}
	}
}

func invalidCursor() error { return sessionlog.Invalid("the cursor is not valid") }
