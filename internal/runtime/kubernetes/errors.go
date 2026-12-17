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

// rejectedError is a request the runtime gives up on. It is returned as it is, never wrapped.
type rejectedError struct {
	code    string
	message string
}

func (e *rejectedError) Error() string { return e.code + ": " + e.message }

func rejected(code, message string) *rejectedError {
	return &rejectedError{code: code, message: message}
}

// classify turns an error of the kube API into a rejection (Invalid, BadRequest, Forbidden) or
// an error to retry (everything else, an exceeded quota and a conflict included).
func classify(err error) error {
	switch {
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		return &rejectedError{code: CodeInvalid, message: err.Error()}
	case apierrors.IsForbidden(err) && !strings.Contains(err.Error(), "exceeded quota"):
		return &rejectedError{code: CodeForbidden, message: err.Error()}
	}
	return fmt.Errorf("kube API: %w", err)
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

// ensure creates the object. An object that exists succeeds when it has the same hash, or when
// the new one has no hash; with another hash it is a rejection.
func ensure[T metav1.Object, C writer[T]](ctx context.Context, l limiter, c C, obj T) error {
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
		return classify(err)
	}
	cur, err := c.Get(ctx, obj.GetName(), metav1.GetOptions{})
	if err != nil {
		return classify(err)
	}
	want := obj.GetAnnotations()[AnnotationHash]
	if want == "" || cur.GetAnnotations()[AnnotationHash] == want {
		return nil
	}
	return rejected(CodeSpecConflict, obj.GetName()+" already exists with another spec")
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
