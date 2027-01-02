// Package routine is the only place that starts goroutines in non-test code.
//
//	g, ctx := routine.NewGroup(ctx)
//	g.Go(httpServer{s}) // a Routine: Name() string, Run(ctx) error
//	err := g.Wait()
//
// Contract:
//   - A routine is a type that implements Routine; Go takes no function value.
//   - Every routine receives the context of the group. Stop ends it without waiting.
//   - Done is closed when the started routines have all returned.
//   - Wait blocks until every routine returns and returns the first error. The first
//     error cancels the context of the others. Wait cancels the context when it returns.
//   - WaitContext is Wait that gives up when its context ends and returns that error.
//   - An error is wrapped with the name of its routine. A panic in a routine becomes an
//     error with the name and the panic value.
//   - A context.Canceled error returned after the context of the group is done is not
//     an error: a routine that stops with its context does not fail the group.
//
// Only the app packages, the reconcile and runtime base packages, internal/worker/environment,
// internal/worker/kubernetesenv and internal/clients import it (the devflow analyzer layerimport).
// It wraps golang.org/x/sync/errgroup, which only this package imports.
package routine
