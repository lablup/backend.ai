package agentimagepurge_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/worker/routines/agentimagepurge"
)

func now() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

type fakeClock struct{}

func (fakeClock) Now() time.Time { return now() }

func (fakeClock) After(time.Duration) <-chan time.Time { return make(chan time.Time) }

// fakeStore hands out the pending requests by batch and keeps the answers.
type fakeStore struct {
	pending []agent.PurgeRequest
	got     []agent.PurgeAnswer
	err     error
}

func (f *fakeStore) PendingImagePurges(_ context.Context, limit int32, _ time.Duration) ([]agent.PurgeRequest, error) {
	if f.err != nil {
		return nil, f.err
	}
	n := min(int(limit), len(f.pending))
	return append([]agent.PurgeRequest(nil), f.pending[:n]...), nil
}

func (f *fakeStore) FinishImagePurge(_ context.Context, a agent.PurgeAnswer) error {
	f.got = append(f.got, a)
	f.pending = f.pending[1:]
	return nil
}

// images answers as the runtime of the images does: a failed call first, then for each image
// the rejection, No such image when it was deleted before, or success.
type images struct {
	deleted  map[string]bool
	purges   map[string]int
	reject   map[string]string
	failNext error
}

func newImages() *images {
	return &images{deleted: map[string]bool{}, purges: map[string]int{}, reject: map[string]string{}}
}

func (i *images) PurgeImages(_ context.Context, c agent.PurgeImagesCall) ([]agent.PurgeImageReply, error) {
	if err := i.failNext; err != nil {
		i.failNext = nil
		return nil, err
	}
	replies := make([]agent.PurgeImageReply, 0, len(c.Images))
	for _, img := range c.Images {
		i.purges[img]++
		switch msg, ok := i.reject[img]; {
		case ok:
			replies = append(replies, agent.PurgeImageReply{Image: img, Error: msg})
		case i.deleted[img]:
			replies = append(replies, agent.PurgeImageReply{Image: img, Error: "No such image: " + img})
		default:
			i.deleted[img] = true
			replies = append(replies, agent.PurgeImageReply{Image: img})
		}
	}
	return replies, nil
}

func opts() agentimagepurge.Options {
	return agentimagepurge.Options{CheckInterval: time.Second, Batch: 2, CallTimeout: time.Second, Expiry: time.Minute}
}

func request(names ...string) agent.PurgeRequest {
	req := agent.PurgeRequest{
		ID: uuid.Must(uuid.NewV7()), AgentID: entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())),
	}
	for _, n := range names {
		id := uuid.Must(uuid.NewV7())
		req.Images = append(req.Images, agent.PurgeImage{ImageID: &id, Name: n})
	}
	return req
}

func build(t *testing.T, st *fakeStore, rt agentimagepurge.Runtime) *agentimagepurge.Routine {
	t.Helper()
	r, err := agentimagepurge.New(st, rt, fakeClock{}, opts())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCheckDeletesTheImagesAndEndsTheRequestSucceeded(t *testing.T) {
	st, rt := &fakeStore{pending: []agent.PurgeRequest{request("a:1", "b:2")}}, newImages()
	if err := build(t, st, rt).Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(st.got) != 1 || st.got[0].Status != agent.PurgeSucceeded || st.got[0].Message != "" {
		t.Fatalf("answers = %+v, want one succeeded", st.got)
	}
	if !rt.deleted["a:1"] || !rt.deleted["b:2"] {
		t.Fatal("the runtime did not delete both images")
	}
}

func TestCheckRecordsTheErrorOfARejectedImage(t *testing.T) {
	st, rt := &fakeStore{pending: []agent.PurgeRequest{request("a:1", "busy:1")}}, newImages()
	rt.reject["busy:1"] = "in use by a container"
	if err := build(t, st, rt).Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := st.got[0]
	if got.Status != agent.PurgeFailed || got.Images[0].Error != "" || got.Images[1].Error != "in use by a container" {
		t.Fatalf("answer = %+v, want failed with the error of busy:1 only", got)
	}
}

func TestCheckAsksOnceForAnImageNamedTwice(t *testing.T) {
	st, rt := &fakeStore{pending: []agent.PurgeRequest{request("a:1", "a:1")}}, newImages()
	if err := build(t, st, rt).Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st.got[0].Status != agent.PurgeSucceeded || rt.purges["a:1"] != 1 {
		t.Fatalf("answer = %+v with %d requests, want succeeded and 1 request", st.got[0], rt.purges["a:1"])
	}
}

func TestCheckFailsARequestAloneWhenTheCallFailsOrItIsExpired(t *testing.T) {
	old := request("old:1")
	old.Expired = true
	st, rt := &fakeStore{pending: []agent.PurgeRequest{old, request("down:1"), request("ok:1")}}, newImages()
	rt.failNext = errors.New("agent unreachable")
	if err := build(t, st, rt).Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		status agent.PurgeStatus
		msg    string
	}{{agent.PurgeFailed, agentimagepurge.ExpiredMessage}, {agent.PurgeFailed, "agent unreachable"}, {agent.PurgeSucceeded, ""}}
	if len(st.got) != len(want) {
		t.Fatalf("answers = %d, want %d", len(st.got), len(want))
	}
	for i, w := range want {
		if st.got[i].Status != w.status || st.got[i].Message != w.msg {
			t.Errorf("answer %d = %+v, want %s %q", i, st.got[i], w.status, w.msg)
		}
	}
	if rt.purges["old:1"] != 0 {
		t.Error("the runtime got the expired request")
	}
}

// blocking is a runtime whose call ends only with its context.
type blocking struct{}

func (blocking) PurgeImages(ctx context.Context, _ agent.PurgeImagesCall) ([]agent.PurgeImageReply, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestCheckFailsARequestWhoseCallTimesOut(t *testing.T) {
	st := &fakeStore{pending: []agent.PurgeRequest{request("a:1")}}
	o := opts()
	o.CallTimeout = 10 * time.Millisecond
	r, err := agentimagepurge.New(st, blocking{}, fakeClock{}, o)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := st.got[0]; got.Status != agent.PurgeFailed || got.Message != context.DeadlineExceeded.Error() {
		t.Fatalf("answer = %+v, want failed with the deadline", got)
	}
}

func TestWithoutARuntimeEveryRequestFails(t *testing.T) {
	st := &fakeStore{pending: []agent.PurgeRequest{request("a:1")}}
	if err := build(t, st, nil).Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := st.got[0]; got.Status != agent.PurgeFailed || got.Message != agentimagepurge.NoRuntimeMessage {
		t.Fatalf("answer = %+v, want failed with %q", got, agentimagepurge.NoRuntimeMessage)
	}
}

func TestCheckReadsUntilABatchIsNotFull(t *testing.T) {
	st := &fakeStore{pending: []agent.PurgeRequest{request("a:1"), request("b:1"), request("c:1")}}
	if err := build(t, st, newImages()).Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(st.got) != 3 {
		t.Fatalf("answers = %d, want 3", len(st.got))
	}
}

func TestCheckReturnsTheErrorOfTheStore(t *testing.T) {
	st := &fakeStore{err: errors.New("db down")}
	if err := build(t, st, newImages()).Check(t.Context()); err == nil {
		t.Fatal("Check succeeded with a failing store")
	}
}

func TestNewRefusesMissingPartsAndBadOptions(t *testing.T) {
	if _, err := agentimagepurge.New(nil, newImages(), fakeClock{}, opts()); err == nil {
		t.Error("New without a store succeeded")
	}
	if _, err := agentimagepurge.New(&fakeStore{}, newImages(), fakeClock{}, agentimagepurge.Options{}); err == nil {
		t.Error("New with zero options succeeded")
	}
}
