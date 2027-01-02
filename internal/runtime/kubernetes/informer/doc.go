// Package informer holds the transform of the informers of the Kubernetes runtime. A client-go
// informer takes the transform as a function of `any`, so the package is the one place of the
// runtime that `anyuse.allow` of `.golangci.yml` lists.
package informer
