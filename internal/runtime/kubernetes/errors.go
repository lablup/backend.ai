package kubernetes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// rejectedError is a request the runtime gives up on. kernelReply and networkReply tell it from an
// error to retry by a type assertion, not errors.As, so a function between the kube API call and
// them returns it as it is and wraps only an error to retry.
type rejectedError struct {
	code    string
	message string
}

func (e *rejectedError) Error() string { return e.code + ": " + e.message }

func rejected(code, message string) *rejectedError {
	return &rejectedError{code: code, message: message}
}

// classify turns an error of the kube API into a rejection (Invalid, BadRequest, Forbidden,
// 413) or an error to retry (everything else, an exceeded quota and a conflict included).
func classify(err error) error {
	switch {
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		return &rejectedError{code: CodeInvalid, message: err.Error()}
	case apierrors.IsRequestEntityTooLargeError(err):
		return &rejectedError{code: CodeTooLarge, message: err.Error()}
	case apierrors.IsForbidden(err) && !exceededQuota(err):
		return &rejectedError{code: CodeForbidden, message: err.Error()}
	}
	return fmt.Errorf("kube API: %w", err)
}

// classifyCreate is classify for a create: a NotFound there is a missing API or namespace, which
// a retry does not fix.
func classifyCreate(err error) error {
	if apierrors.IsNotFound(err) {
		return &rejectedError{code: CodeNotFound, message: err.Error()}
	}
	return classify(err)
}

// exceededQuota reports whether a Forbidden is a ResourceQuota that has no room. The admission
// plugin sets no cause, so the message of the Status is what tells it.
func exceededQuota(err error) bool {
	st, ok := err.(apierrors.APIStatus)
	return ok && strings.Contains(st.Status().Message, "exceeded quota")
}

// kernelReply splits err into the reply of a kernel request and the error to retry.
func kernelReply(err error) (session.Reply, error) {
	if err == nil {
		return session.Reply{}, nil
	}
	if r, ok := err.(*rejectedError); ok {
		return session.Reply{Rejected: true, Code: r.code, Message: r.message}, nil
	}
	return session.Reply{}, err
}

// networkReply splits err into the reply of a network request and the error to retry.
func networkReply(err error) (network.Reply, error) {
	if err == nil {
		return network.Reply{}, nil
	}
	if r, ok := err.(*rejectedError); ok {
		return network.Reply{Rejected: true, Code: r.code, Message: r.message}, nil
	}
	return network.Reply{}, err
}

// limiter bounds the requests in flight.
type limiter chan struct{}

func newLimiter(n int) limiter { return make(limiter, n) }

// acquire waits for a slot. The caller defers the function it returns.
func (l limiter) acquire(ctx context.Context) (func(), error) {
	select {
	case l <- struct{}{}:
		return func() { <-l }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for a kube API slot: %w", ctx.Err())
	}
}

// writer is the part of a typed client that creates and reads an object.
type writer[T metav1.Object] interface {
	Create(ctx context.Context, obj T, opts metav1.CreateOptions) (T, error)
	Get(ctx context.Context, name string, opts metav1.GetOptions) (T, error)
}

// stamp sets the hash of the object as it is on the object. A later request for the same name
// succeeds when its hash is the same.
func stamp[T metav1.Object](obj T) (T, error) {
	body, err := json.Marshal(obj)
	if err != nil {
		return obj, fmt.Errorf("encode the object: %w", err)
	}
	sum := sha256.Sum256(body)
	ann := obj.GetAnnotations()
	if ann == nil {
		ann = map[string]string{}
	}
	ann[AnnotationHash] = hex.EncodeToString(sum[:])
	obj.SetAnnotations(ann)
	return obj, nil
}

// obtain creates the object, or reads the one that exists. created is true when it created it,
// and cur is then the object given.
func obtain[T metav1.Object, C writer[T]](ctx context.Context, l limiter, c C, obj T) (cur T, created bool, err error) {
	release, err := l.acquire(ctx)
	if err != nil {
		return obj, false, err
	}
	defer release()
	_, err = c.Create(ctx, obj, metav1.CreateOptions{})
	if err == nil {
		return obj, true, nil
	}
	if !apierrors.IsAlreadyExists(err) {
		return obj, false, classifyCreate(err)
	}
	cur, err = c.Get(ctx, obj.GetName(), metav1.GetOptions{})
	if err != nil {
		return obj, false, classify(err)
	}
	return cur, false, nil
}

// sameSpec is true when the object has the hash of the wanted one, or the wanted one has none.
func sameSpec[T metav1.Object](cur, want T) bool {
	h := want.GetAnnotations()[AnnotationHash]
	return h == "" || cur.GetAnnotations()[AnnotationHash] == h
}

func specConflict(name string) error {
	return rejected(CodeSpecConflict, name+" already exists with another spec")
}

// ensure creates the object. An object that exists succeeds when it has the same hash, or when
// the new one has no hash; with another hash it is a rejection.
func ensure[T metav1.Object, C writer[T]](ctx context.Context, l limiter, c C, obj T) error {
	cur, created, err := obtain(ctx, l, c, obj)
	if err != nil || created || sameSpec(cur, obj) {
		return err
	}
	return specConflict(obj.GetName())
}

// updater is the part of a typed client that creates, reads and replaces an object.
type updater[T metav1.Object] interface {
	writer[T]
	Update(ctx context.Context, obj T, opts metav1.UpdateOptions) (T, error)
}

// upsert creates the object, or replaces the one that exists when its hash differs, as for a
// credential that was rotated.
func upsert[T metav1.Object, C updater[T]](ctx context.Context, l limiter, c C, obj T) error {
	release, err := l.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	_, err = c.Create(ctx, obj, metav1.CreateOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsAlreadyExists(err) {
		return classifyCreate(err)
	}
	cur, err := c.Get(ctx, obj.GetName(), metav1.GetOptions{})
	if err != nil {
		return classify(err)
	}
	if cur.GetAnnotations()[AnnotationHash] == obj.GetAnnotations()[AnnotationHash] {
		return nil
	}
	obj.SetResourceVersion(cur.GetResourceVersion())
	if _, err := c.Update(ctx, obj, metav1.UpdateOptions{}); err != nil {
		return classify(err)
	}
	return nil
}

// converge makes the object what it is wanted: it reads first and does nothing for an object
// that has the same hash, so the steady state is one request. An absent object is created and
// one with another hash is replaced.
func converge[T metav1.Object, C updater[T]](ctx context.Context, l limiter, c C, obj T) error {
	cur, ok, err := find(ctx, l, c, obj.GetName())
	if err != nil {
		return err
	}
	if ok && cur.GetAnnotations()[AnnotationHash] == obj.GetAnnotations()[AnnotationHash] {
		return nil
	}
	return upsert(ctx, l, c, obj)
}

// getter is the part of a typed client that reads an object.
type getter[T metav1.Object] interface {
	Get(ctx context.Context, name string, opts metav1.GetOptions) (T, error)
}

// find reads the object. ok is false when it is absent.
func find[T metav1.Object, C getter[T]](ctx context.Context, l limiter, c C, name string) (T, bool, error) {
	var zero T
	release, err := l.acquire(ctx)
	if err != nil {
		return zero, false, err
	}
	defer release()
	obj, err := c.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return zero, false, nil
	}
	if err != nil {
		return zero, false, classify(err)
	}
	return obj, true, nil
}

// lister is the part of a typed client that lists objects.
type lister[L any] interface {
	List(ctx context.Context, opts metav1.ListOptions) (L, error)
}

// list lists the objects of the selector.
func list[L any, C lister[L]](ctx context.Context, l limiter, c C, selector string) (L, error) {
	var zero L
	release, err := l.acquire(ctx)
	if err != nil {
		return zero, err
	}
	defer release()
	out, err := c.List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return zero, classify(err)
	}
	return out, nil
}

// eraser is the part of a typed client that deletes an object.
type eraser interface {
	Delete(ctx context.Context, name string, opts metav1.DeleteOptions) error
}

// removal is the deletion of an object by name with the options.
type removal[C eraser] struct {
	client C
	name   string
	opts   metav1.DeleteOptions
}

// drop is the deletion of the object of the name.
func drop[C eraser](c C, name string) removal[C] { return removal[C]{client: c, name: name} }

// with sets the options of the deletion.
func (d removal[C]) with(opts metav1.DeleteOptions) removal[C] {
	d.opts = opts
	return d
}

// remove deletes the object. An absent object is success.
func remove[C eraser](ctx context.Context, l limiter, d removal[C]) error {
	release, err := l.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err := d.client.Delete(ctx, d.name, d.opts); err != nil && !apierrors.IsNotFound(err) {
		return classify(err)
	}
	return nil
}
