package victorialogs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/logquery"
)

// The fields of a line, as the Collector writes them.
const (
	fieldStream = "log.iostream"
	fieldOffset = "log.file.record_offset"
)

// timeLayout writes all nine digits of the second: the store widens the upper bound of a time to
// the last digit written.
const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

// Query reads one page of the lines of q from one instance.
func (s *source) Query(ctx context.Context, q logquery.Query) (logquery.Result, error) {
	var none logquery.Result
	if q.Limit < 1 {
		return none, logquery.InvalidLimit(q.Limit)
	}
	timeout := s.options.Timeout
	if q.Timeout > 0 {
		timeout = q.Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if q.After == nil {
		return s.readFirst(ctx, q)
	}
	next, err := s.resume(q.After)
	if err != nil {
		return none, err
	}
	if outside(next.after.Time, q.Filter) {
		return none, logquery.InvalidPosition(nil)
	}
	next.query = q
	res, lost, err := s.read(ctx, next)
	if lost {
		return none, logquery.InstanceChanged(err)
	}
	return res, err
}

// readFirst reads the first page from the first address that can be read. Each address gets its
// share of the time left, so that one that does not answer leaves time for the next.
func (s *source) readFirst(ctx context.Context, q logquery.Query) (logquery.Result, error) {
	var res logquery.Result
	var lost bool
	var err error
	for i, address := range s.addresses {
		res, lost, err = s.readShare(ctx, page{query: q, address: address}, len(s.addresses)-i)
		if !lost {
			break
		}
	}
	return res, err
}

// readShare reads p in one of the shares of the time left of ctx.
func (s *source) readShare(ctx context.Context, p page, shares int) (logquery.Result, bool, error) {
	if deadline, ok := ctx.Deadline(); ok {
		share, cancel := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(shares))
		defer cancel()
		return s.read(share, p)
	}
	return s.read(ctx, p)
}

func outside(t time.Time, f logquery.Filter) bool {
	return (f.Since != nil && t.Before(*f.Since)) || (f.Until != nil && t.After(*f.Until))
}

// page is one page of a query on one instance. after is the zero value for the first page.
type page struct {
	query   logquery.Query
	address string
	after   position
}

// read reads p. The bool says the instance could not be read.
func (s *source) read(ctx context.Context, p page) (logquery.Result, bool, error) {
	form := url.Values{"query": {queryText(p)}}
	if len(p.query.Conditions) > 0 {
		form.Set("extra_stream_filters", streamFilter(p.query.Conditions))
	}
	if deadline, ok := ctx.Deadline(); ok {
		form.Set("timeout", strconv.FormatInt(max(time.Until(deadline).Milliseconds(), 1), 10)+"ms")
	}
	limit := s.options.MaxResponseBytes
	if p.query.MaxResponseBytes > 0 && p.query.MaxResponseBytes < limit {
		limit = p.query.MaxResponseBytes
	}
	body, lost, err := s.post(ctx, request{address: p.address, form: form, limit: limit})
	if err != nil {
		return logquery.Result{}, lost, err
	}
	res, err := lines(p, body)
	// An answer that cannot be read is a failure of the instance.
	return res, err != nil, err
}

// streamFilter is the LogsQL filter of the conditions on the stream fields.
func streamFilter(conditions []logquery.Condition) string {
	// A stream filter has no parentheses, so each alternative repeats the other conditions.
	alternatives := []string{""}
	for _, c := range conditions {
		var next []string
		for _, have := range alternatives {
			for a := &c; a != nil; a = a.Or {
				part := strconv.Quote(a.Label) + `!=""`
				if !a.Present {
					part = strconv.Quote(a.Label) + " in(" + quoted(a.Values) + ")"
				}
				if have != "" {
					part = have + "," + part
				}
				next = append(next, part)
			}
		}
		alternatives = next
	}
	return "_stream:{" + strings.Join(alternatives, " or ") + "}"
}

func quoted(values []string) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = strconv.Quote(v)
	}
	return strings.Join(out, ",")
}

// queryText is the LogsQL of the filter and the order of p.
func queryText(p page) string {
	f, newest := p.query.Filter, p.query.Order == logquery.NewestFirst
	since, until := f.Since, f.Until
	// Lines of the time of the Position are read again and skipped.
	if p.after.Skip > 0 {
		if newest {
			until = &p.after.Time
		} else {
			since = &p.after.Time
		}
	}
	var filters []string
	if since != nil {
		filters = append(filters, "_time:>="+storeTime(*since))
	}
	if until != nil {
		filters = append(filters, "_time:<="+storeTime(*until))
	}
	if f.Stream != "" {
		filters = append(filters, strconv.Quote(fieldStream)+":="+strconv.Quote(string(f.Stream)))
	}
	if len(f.Kernels) > 0 {
		ids := make([]string, len(f.Kernels))
		for i, id := range f.Kernels {
			ids[i] = id.String()
		}
		filters = append(filters, strconv.Quote(logquery.LabelKernel)+":in("+quoted(ids)+")")
	}
	if f.Contains != "" {
		filters = append(filters, "_msg:*"+strconv.Quote(f.Contains)+"*")
	}
	if len(filters) == 0 {
		filters = []string{"*"}
	}
	// The store compares the offsets, which it keeps as text, as numbers.
	keys := []string{"_time", "_stream_id", strconv.Quote(fieldOffset), strconv.Quote(fieldStream), "_msg"}
	if newest {
		for i := range keys {
			keys[i] += " desc"
		}
	}
	return strings.Join(filters, " ") +
		" | sort by (" + strings.Join(keys, ", ") + ")" +
		" offset " + strconv.Itoa(p.after.Skip) + " limit " + strconv.Itoa(p.query.Limit+1) +
		" | fields _time, _msg, " + logquery.LabelSession + ", " + logquery.LabelKernel + ", " + strconv.Quote(fieldStream) +
		", " + logquery.LabelReplicaGroup + ", " + logquery.LabelRuntime
}

// storeTime writes t as a bound of a query. The store keeps a time as int64 nanoseconds and
// answers no line to a bound outside them, so t is cut to their ends.
func storeTime(t time.Time) string {
	if first := time.Unix(0, math.MinInt64); t.Before(first) {
		t = first
	}
	if last := time.Unix(0, math.MaxInt64); t.After(last) {
		t = last
	}
	return t.UTC().Format(timeLayout)
}

// record is one line of an answer. The store leaves out an empty field.
type record struct {
	Time    time.Time `json:"_time"`
	Body    string    `json:"_msg"`
	Session string    `json:"backendai_session_id"`
	Kernel  string    `json:"backendai_kernel_id"`
	Stream  string    `json:"log.iostream"`
	Group   string    `json:"backendai_replica_group_id"`
	Runtime string    `json:"backendai_runtime_id"`
}

// line is the Line of r that at reads on after.
func (r record) line(at position) (logquery.Line, error) {
	encoded, err := json.Marshal(at)
	if err != nil {
		return logquery.Line{}, err
	}
	out := logquery.Line{Time: &r.Time, Body: r.Body, Position: encoded}
	out.SetIDs(r.Session, r.Kernel)
	out.SetReplica(r.Group, r.Runtime)
	switch stream := logquery.Stream(r.Stream); stream {
	case logquery.StreamStdout, logquery.StreamStderr:
		out.Stream = stream
	}
	return out, nil
}

// records reads an answer of the store, one JSON object a line, each with a time.
func records(body []byte) ([]record, error) {
	var out []record
	for _, text := range bytes.Split(body, []byte("\n")) {
		if len(text) == 0 {
			continue
		}
		var r record
		if err := json.Unmarshal(text, &r); err != nil {
			return nil, logquery.Failed(err)
		}
		if r.Time.IsZero() {
			return nil, logquery.Failed(errors.New("a line of the answer has no time"))
		}
		out = append(out, r)
	}
	return out, nil
}

// lines is the Result of the answer to p.
func lines(p page, body []byte) (logquery.Result, error) {
	var out logquery.Result
	read, err := records(body)
	if err != nil {
		return out, err
	}
	at := position{Address: addressID(p.address), Time: p.after.Time, Skip: p.after.Skip}
	for _, r := range read {
		if len(out.Lines) == p.query.Limit {
			out.More = true
			break
		}
		if !r.Time.Equal(at.Time) {
			at.Time, at.Skip = r.Time, 0
		}
		at.Skip++
		line, err := r.line(at)
		if err != nil {
			return logquery.Result{}, logquery.Failed(err)
		}
		out.Lines = append(out.Lines, line)
	}
	return out, nil
}
