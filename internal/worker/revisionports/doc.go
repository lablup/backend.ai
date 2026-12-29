// Package revisionportsjob is the periodic job of the worker that fills the ports and the health
// check of the model revisions that have none, from the model definitions the database holds and
// the model definition files of the model vfolders (BEP-1104). It runs under the lease
// `revision_ports` (`reconcile.Worker.RegisterRoutine`).
//
// One pass reads every model revision with no port, Options.Batch at a time in the order of
// their ids, and fills each with PortlessRevision.Serve of its layers: the ports, the health
// check and what deployment.ServeModel gives a new model revision (the command of the definition,
// the bootstrap script, the environment with the preset values and the metrics endpoint), so that
// the revision runs as main ran it (PortlessRevision.Serve). A revision is left as it is when its
// definition names no port or is not valid. A revision ServeModel refuses gets its ports and
// health check alone, with no startup command, and the pass logs why; a health check that does
// not meet the rules is then left out. A pass logs the number of definitions of the
// database that are not valid once, and each at debug; a failed write is logged and the pass
// goes on. Each pass reads the ones left again.
//
// A revision whose definition can be in the model folder only (deployment.PortlessRevision.NeedsFile)
// is filled from its file, read through Files with no transaction open: the path the revision
// names, or `model-definition.yaml` and then `model-definition.yml`. The layers are the default of
// the runtime variant, the file and the override. When every one of those files is missing or holds
// no definition, the revision is filled from the other two layers. A file that may be there but was
// not read leaves the revision empty, whatever the database holds.
//
//   - One pass reads at most Options.FileReads files. A pass that uses them up starts the next one
//     after the last revision it read, so every revision has its turn.
//   - A revision whose file is refused, too large or not valid, or whose layers name no port,
//     stays empty and is read again after Interval, doubled each time, at most a day. The pass logs how
//     many failed for the first time, and each at debug. This is kept in memory: a restart reads
//     them again.
//   - A vfolder that is not ready, a volume no Storage Proxy serves and a Storage Proxy that cannot
//     be reached are tried again by the next pass. A folder that cannot be opened or read is put off
//     as a failed file is, so it is tried again by the next pass the first time. The pass
//     logs their number once, and each at debug. A volume whose Storage Proxy does not answer is not
//     asked again in the same pass; the other volumes go on.
//   - A read that times out also leaves its volume to the next pass. Its revision is put off like a
//     failed one and read after all the others, so a folder that hangs does not hold them.
//
// The job does not import the store, the database driver or `internal/routine`: it defines the
// interfaces of its store and of the files, and it implements the methods of a routine.
package revisionportsjob
