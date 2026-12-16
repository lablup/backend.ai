// Package historyimport copies the old scheduling histories of the last Options.Period into
// transition_history, once, when the worker starts (BEP-1095). Each source is copied from its
// newest row to its oldest in batches of Options.Batch rows; a batch and the position it
// reached commit together (Store.Save), so a restart goes on after the last committed batch
// and the rows already copied are not copied again. A source whose copy finished is not read
// again. The rows left out are counted per source and logged.
//
// It imports internal/domain only: Store is implemented by store/worker/historyimport.
package historyimport
