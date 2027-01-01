// Package fairsharemachine holds the two periodic jobs of the fair share: the observation, which
// records the usage of the kernels and replicas in the usage buckets, and the calculation, which computes
// the fair share factors and the scheduling ranks of the resource groups from the buckets and
// the weights. They have no Machine and no state of their own: each is a routine for
// `reconcile.Worker.RegisterRoutine` under the lease name `ObserveName` or `CalculateName`, and
// calls the operations of `store/worker/fairshare` through the interfaces of this package.
//
//   - Observer.Run observes at once and after each Options.Interval. A pass that filled its
//     batch is followed by the next without waiting. A failed pass is logged and the next
//     one runs.
//   - Calculator.Run calculates every resource group at once and after each Options.Interval;
//     one group that fails is logged and the others run.
//
// Each runs under its lease, so one worker instance at a time observes and one calculates.
//
// The worker app registers both (`internal/worker/app/jobs.go`); the flags
// `-fair-share-observe-interval` and `-fair-share-calculate-interval` set the periods.
package fairsharemachine
