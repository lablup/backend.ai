// Package artifactregistryscanmachine is the Machine of the artifact registry scan: the
// transitions of artifactregistry.ScanTransitions and the Action that starts the scan. It runs
// the operations of `store/worker/artifactregistryscan` through Store and decides the result
// of each row from the facts they return.
//
//   - begin_scan: a moved scan is Done, any other Stale.
//   - finish_scan: a scan whose observation is succeeded is settled and Done.
//   - fail_scan: a scan whose observation is failed, or that ran past Options.Timeout, is
//     settled as failed and Done.
//   - start_scan (Action, running): asks the Storage Proxy for the scan through Proxy.
package artifactregistryscanmachine
