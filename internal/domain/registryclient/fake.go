package registryclient

import (
	"context"
	"sync"
)

// Fake is a Client that answers from values the test set, for the tests of the Machine and
// the store. Build it with NewFake.
type Fake struct {
	mu    sync.Mutex
	pages map[string][]Page
	err   map[string]error
	quota map[string]*int64

	// Requests are the ScanPage calls, in order.
	Requests []ScanRequest
}

// NewFake returns a Fake with no page and no quota.
func NewFake() *Fake {
	return &Fake{pages: map[string][]Page{}, err: map[string]error{}, quota: map[string]*int64{}}
}

// key is the namespace and the reference a ScanPage call asks for.
func key(t Target, reference string) string { return t.URL + "/" + t.Namespace + "#" + reference }

// QueuePages sets the pages ScanPage returns, one for each call, for the namespace and the
// reference ("" for the whole namespace). A call after the last page returns an empty page.
func (f *Fake) QueuePages(t Target, reference string, pages ...Page) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages[key(t, reference)] = pages
}

// FailScan makes ScanPage return err for the namespace and the reference.
func (f *Fake) FailScan(t Target, reference string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err[key(t, reference)] = err
}

// ScanPage returns the next queued page.
func (f *Fake) ScanPage(_ context.Context, req ScanRequest) (Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests = append(f.Requests, req)
	k := key(req.Target, req.Reference)
	if err := f.err[k]; err != nil {
		return Page{}, err
	}
	pages := f.pages[k]
	if len(pages) == 0 {
		return Page{}, nil
	}
	f.pages[k] = pages[1:]
	return pages[0], nil
}

// Quota returns the quota set for the namespace.
func (f *Fake) Quota(_ context.Context, t Target) (Quota, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err[key(t, "quota")]; err != nil {
		return Quota{}, err
	}
	return Quota{LimitBytes: f.quota[key(t, "")]}, nil
}

// SetQuota stores the limit.
func (f *Fake) SetQuota(_ context.Context, t Target, limitBytes int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err[key(t, "quota")]; err != nil {
		return err
	}
	f.quota[key(t, "")] = &limitBytes
	return nil
}

// DeleteQuota removes the limit.
func (f *Fake) DeleteQuota(_ context.Context, t Target) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err[key(t, "quota")]; err != nil {
		return err
	}
	delete(f.quota, key(t, ""))
	return nil
}

// FailQuota makes the quota calls return err for the namespace.
func (f *Fake) FailQuota(t Target, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err[key(t, "quota")] = err
}
