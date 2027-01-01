// Package workerfairshare is the store of the fair share jobs of the worker
// (`worker/machines/fairshare`). It reads the kernels, the replicas, the resource allocations, the
// agents and the scheduling profile with its own queries.
//
//   - Observe locks the running kernels and the kernels that ended after their last
//     observation. For each it writes the usage records of the slices since its last
//     observation, adds their usage to the domain, project and user buckets of their day and
//     moves kernels.last_observed_at, in one transaction. Running again with no new time to
//     observe records nothing.
//     A replica that runs without a session (runtime_id is set) is recorded the same way from
//     replicas.started_at and terminated_at and moves replicas.last_observed_at; its user is the
//     owner of the deployment and its resource group the one of the deployment. A replica that
//     runs as a session is recorded by its kernels.
//   - Calculate reads the weights, the usage buckets in the lookback and the scheduling profile
//     of one resource group, runs fairshare.Calculate and upserts the fair share rows (factor,
//     normalized usage, lookback, rank, decayed usage per slot). It never writes weight. It
//     takes the time as an argument, so the same input gives the same rows.
//   - Both set the capacity of the slot rows of the usage buckets to the capacity of the alive,
//     schedulable agents of the resource group, without a node label value it does not select. Observe sets the rows of the buckets it wrote,
//     Calculate every bucket of the group. Both lock the rows by bucket and slot.
//   - A kernel or replica that was never observed is recorded from the start of the lookback of its profile
//     at the earliest, and Observe reads those that ended within the longest lookback of
//     any profile.
package workerfairshare
