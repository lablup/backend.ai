package resolver

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

type callerKey struct{}

// recordingOps records the caller and the ids of each KernelGroupsOf read.
type recordingOps struct {
	sessionapi.Ops
	mu    sync.Mutex
	reads map[string][]entity.SessionID
	calls int
}

func (o *recordingOps) KernelGroupsOf(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.KernelGroupList], error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls++
	who, _ := ctx.Value(callerKey{}).(string)
	o.reads[who] = append(o.reads[who], ids...)
	out := query.Partial[entity.SessionID, session.KernelGroupList]{}
	for _, id := range ids {
		out.Successes = append(out.Successes, session.KernelGroupList{SessionID: id})
	}
	return out, nil
}

// The loaders of a request read only for that request: the reads of two requests that run at
// the same time are two batches, each with the context of its own caller.
func TestSessionLoadersDoNotMixRequests(t *testing.T) {
	ops := &recordingOps{reads: map[string][]entity.SessionID{}}
	r := &Resolver{Sessions: ops, Options: Options{NodeWait: 100 * time.Millisecond}}
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	var wg sync.WaitGroup
	for who, id := range map[string]uuid.UUID{"alice": a, "bob": b} {
		ctx := context.WithValue(context.WithValue(t.Context(), loadersKey{}, r.newLoaders()), callerKey{}, who)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.kernelGroupsOf(ctx, id); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(ops.reads["alice"]) != 1 || ops.reads["alice"][0] != sessionID(a) {
		t.Errorf("alice read %v, want only her session", ops.reads["alice"])
	}
	if len(ops.reads["bob"]) != 1 || ops.reads["bob"][0] != sessionID(b) {
		t.Errorf("bob read %v, want only his session", ops.reads["bob"])
	}
}

// Sessions asked in one request are one read.
func TestSessionLoadersBatchOneRequest(t *testing.T) {
	ops := &recordingOps{reads: map[string][]entity.SessionID{}}
	r := &Resolver{Sessions: ops, Options: Options{NodeWait: 100 * time.Millisecond}}
	ctx := context.WithValue(context.WithValue(t.Context(), loadersKey{}, r.newLoaders()), callerKey{}, "alice")
	var wg sync.WaitGroup
	for range 3 {
		id := uuid.Must(uuid.NewV7())
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.kernelGroupsOf(ctx, id); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := len(ops.reads["alice"]); got != 3 {
		t.Errorf("ids read = %d, want 3", got)
	}
	if ops.calls != 1 {
		t.Errorf("reads = %d, want 1", ops.calls)
	}
}

type sessionReadOps struct {
	sessionapi.Ops
	mu      sync.Mutex
	bulk    int
	details int
}

func (o *sessionReadOps) BulkGet(_ context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Session], error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.bulk++
	var out query.Partial[entity.SessionID, session.Session]
	for _, id := range ids {
		out.Successes = append(out.Successes, session.Session{ID: id})
	}
	return out, nil
}

func (o *sessionReadOps) Details(_ context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Detail], error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.details++
	var out query.Partial[entity.SessionID, session.Detail]
	for _, id := range ids {
		out.Successes = append(out.Successes, session.Detail{SessionID: id})
	}
	return out, nil
}

// detailsFailOps fails the details of one session.
type detailsFailOps struct {
	sessionReadOps
	bad entity.SessionID
}

func (o *detailsFailOps) Details(ctx context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Detail], error) {
	res, _ := o.sessionReadOps.Details(ctx, ids)
	var out query.Partial[entity.SessionID, session.Detail]
	for _, d := range res.Successes {
		if d.SessionID == o.bad {
			out.Failed = append(out.Failed, query.Failure[entity.SessionID]{ID: d.SessionID, Err: errors.New("details failed")})
			continue
		}
		out.Successes = append(out.Successes, d)
	}
	return out, nil
}

// A session whose details failed to read is nil and the other sessions of the request are read.
func TestSessionReferenceIsNilWhenItsDetailsFailed(t *testing.T) {
	good, bad := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ops := &detailsFailOps{bad: sessionID(bad)}
	r := &Resolver{Options: Options{NodeWait: 100 * time.Millisecond}}
	r.UseSessions(ops)
	ctx := context.WithValue(t.Context(), loadersKey{}, r.newLoaders())
	nodes, err := r.resolveNodes(ctx, []string{
		compat.EncodeID(sessionTypeName, sessionID(good)), compat.EncodeID(sessionTypeName, sessionID(bad)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := nodes[0].(*gen.Session); !ok || n.EntityID != good {
		t.Errorf("good session = %v", nodes[0])
	}
	if nodes[1] != nil {
		t.Errorf("bad session = %v, want nil", nodes[1])
	}
}

// The session of each kernel of a page is one BulkGet and one read of the details.
func TestSessionReferencesAreOneRead(t *testing.T) {
	ops := &sessionReadOps{}
	r := &Resolver{Sessions: ops, Options: Options{NodeWait: 100 * time.Millisecond}}
	ctx := context.WithValue(t.Context(), loadersKey{}, r.newLoaders())
	var wg sync.WaitGroup
	for range 4 {
		id := uuid.Must(uuid.NewV7())
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := r.sessionOf(ctx, id)
			if err != nil || n == nil || n.EntityID != id {
				t.Errorf("session = %v, %v", n, err)
			}
		}()
	}
	wg.Wait()
	if ops.bulk != 1 || ops.details != 1 {
		t.Errorf("BulkGet %d, Details %d, want 1 each", ops.bulk, ops.details)
	}
}

// `node` and `nodes` read the sessions of a request in one read.
func TestNodesOfSessions(t *testing.T) {
	ops := &sessionReadOps{}
	r := &Resolver{Sessions: ops, Options: Options{NodeWait: 100 * time.Millisecond}}
	ctx := context.WithValue(t.Context(), loadersKey{}, r.newLoaders())
	ids := []string{
		compat.EncodeID(sessionTypeName, sessionID(uuid.Must(uuid.NewV7()))),
		compat.EncodeID(sessionTypeName, sessionID(uuid.Must(uuid.NewV7()))),
	}
	nodes, err := r.resolveNodes(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range nodes {
		if s, ok := n.(*gen.Session); !ok || s.ID != ids[i] {
			t.Errorf("node %d = %v, want the session of %s", i, n, ids[i])
		}
	}
	if ops.bulk != 1 {
		t.Errorf("BulkGet %d, want 1", ops.bulk)
	}
}

// The link fields of the sessions of one request read the session rows in one BulkGet.
func TestSessionRowsLoaderBatchesOneRequest(t *testing.T) {
	ops := &sessionReadOps{}
	r := &Resolver{Sessions: ops, Options: Options{NodeWait: 100 * time.Millisecond}}
	ctx := context.WithValue(t.Context(), loadersKey{}, r.newLoaders())
	var wg sync.WaitGroup
	for range 3 {
		id := uuid.Must(uuid.NewV7())
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.sessionLoadersOf(ctx).rows.Load(ctx, id); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ops.bulk != 1 {
		t.Errorf("BulkGet reads = %d, want 1", ops.bulk)
	}
}
