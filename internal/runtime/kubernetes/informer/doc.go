// Package informer holds the transform of the informers of the Kubernetes runtime. A client-go
// informer takes the transform as a function of `any`, so the package is the one place of the
// runtime that is an `anyBoundaries` entry of the `anyuse` analyzer.
package informer
