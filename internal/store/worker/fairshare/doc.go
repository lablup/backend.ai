// Package workerfairshare is the store of the fair share jobs of the worker
// (`worker/machines/fairshare`). It reads the kernels, the resource allocations, the agents and
// the scheduling profile with its own queries.
//
//   - Observe locks the running kernels and the kernels that ended after their last
//     observation. For each it writes the usage records of the slices since its last
//     observation, adds their usage to the domain, project and user buckets of their day and
//     moves kernels.last_observed_at, in one transaction. Running again with no new time to
//     observe records nothing.
//   - Calculate reads the weights, the usage buckets in the lookback and the scheduling profile
//     of one resource group, runs fairshare.Calculate and upserts the fair share rows (factor,
//     normalized usage, lookback, rank, decayed usage per slot). It never writes weight. It
//     takes the time as an argument, so the same input gives the same rows.
//   - Both set the capacity of the slot rows of the usage buckets of the group to the capacity of
//     its alive, schedulable agents.
package workerfairshare
