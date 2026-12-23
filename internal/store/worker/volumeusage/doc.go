// Package workervolumeusage is the store of the job that computes the usage of the quota scopes of
// the storage volumes (`worker/volumeusage`, BEP-1100).
//
//   - Targets returns one ready volume of each of the names (the oldest of the volumes of one
//     name), with the computation that has not ended.
//   - Begin records the computation of a volume that has none, with its runtime object, which keeps
//     the attempts of the Storage Proxy request. Of two servers one wins.
//   - End forgets the computation of a volume and deletes its runtime object. A computation that is
//     not the recorded one is left as it is.
//   - Save ends the computation as End does and, in the same transaction, stores its usages: the
//     rows of the quota scopes whose bytes differ are written, the rows of the scopes that are gone
//     are deleted and the volume records when the usages were computed. Usages of a computation that
//     is not the recorded one, or computed no later than the stored ones, are not stored.
package workervolumeusage
