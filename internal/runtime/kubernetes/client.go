package kubernetes

import (
	"fmt"
	"net/http"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
)

// restConfig is the connection of the options that name an address.
func restConfig(o Options) *rest.Config {
	cfg := &rest.Config{Host: o.Address}
	cfg.CAData = o.CAData
	if o.Token != nil {
		cfg.Wrap(func(rt http.RoundTripper) http.RoundTripper { return tokenTransport{next: rt, src: o.Token} })
	}
	return cfg
}

// newClient builds the kube API client of the options that name an address.
func newClient(o Options) (kubernetes.Interface, error) {
	c, err := kubernetes.NewForConfig(restConfig(o))
	if err != nil {
		return nil, fmt.Errorf("build the kube API client: %w", err)
	}
	return c, nil
}

// newMetadataClient builds the metadata client of the options that name an address.
func newMetadataClient(o Options) (metadata.Interface, error) {
	m, err := metadata.NewForConfig(restConfig(o))
	if err != nil {
		return nil, fmt.Errorf("build the kube metadata client: %w", err)
	}
	return m, nil
}

// newDynamicClient builds the dynamic client of the options that name an address.
func newDynamicClient(o Options) (dynamic.Interface, error) {
	d, err := dynamic.NewForConfig(restConfig(o))
	if err != nil {
		return nil, fmt.Errorf("build the kube dynamic client: %w", err)
	}
	return d, nil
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
