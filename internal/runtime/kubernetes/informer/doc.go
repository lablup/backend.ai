// Package informer holds the transform and the event handlers of the informers of the Kubernetes
// runtime. A client-go informer takes them as functions of `any`, so the package is the one place
// of the runtime that `anyuse.allow` of `.golangci.yml` lists.
package informer
