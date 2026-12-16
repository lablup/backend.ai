// Package artifactrevisionmachine is the Machine of the artifact revision: the transitions of
// artifactrevision.Rules and the two Actions that start the storage operations. It runs the
// operations of `store/worker/artifactrevision` through Store and decides the result of each
// row from the facts they return.
//
//   - Each Rule is a Step: a revision the store moved is Done, any other Stale.
//   - start_import (Action, pulling): asks the Storage Proxy to pull the files.
//   - cleanup_files (Action, cleaning): asks the Storage Proxy to stop the import and remove
//     the files. The files of a target vfolder stay.
//
// Options.RequireApproval chooses request_approval in place of finish_import.
package artifactrevisionmachine
