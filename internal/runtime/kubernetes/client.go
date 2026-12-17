package kubernetes

import (
	"fmt"
	"net/http"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// newClient builds the kube API client of the options that name an address.
func newClient(o Options) (kubernetes.Interface, error) {
	cfg := &rest.Config{Host: o.Address}
	cfg.CAData = o.CAData
	if o.Token != nil {
		cfg.Wrap(func(rt http.RoundTripper) http.RoundTripper { return tokenTransport{next: rt, src: o.Token} })
	}
	c, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("build the kube API client: %w", err)
	}
	return c, nil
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
