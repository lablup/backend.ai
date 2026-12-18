package kubernetes

import (
	"fmt"
	"net/http"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// clients are the typed and the dynamic kube API clients of one cluster.
type clients struct {
	typed   kubernetes.Interface
	dynamic dynamic.Interface
}

// newClient builds the clients of the options that name an address.
func newClient(o Options) (clients, error) {
	cfg := &rest.Config{Host: o.Address}
	cfg.CAData = o.CAData
	if o.Token != nil {
		cfg.Wrap(func(rt http.RoundTripper) http.RoundTripper { return tokenTransport{next: rt, src: o.Token} })
	}
	c, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return clients{}, fmt.Errorf("build the kube API client: %w", err)
	}
	d, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return clients{}, fmt.Errorf("build the dynamic kube API client: %w", err)
	}
	return clients{typed: c, dynamic: d}, nil
}

// tokenTransport sets the bearer token of the source on each request.
type tokenTransport struct {
	next http.RoundTripper
	src  TokenSource
}

func (t tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := t.src.Token(req.Context())
	if err != nil {
		return nil, fmt.Errorf("get the token of the cluster: %w", err)
	}
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+token)
	return t.next.RoundTrip(clone)
}
