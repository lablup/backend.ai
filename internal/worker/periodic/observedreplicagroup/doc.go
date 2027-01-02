// Package observedreplicagroupjob is the job that asks the execution environments about the
// replica groups they run and records the replicas they report. The worker that holds the lease
// of the job runs it. A group whose environment could not be asked, or has no report of it, is
// left as it is. A replica that the reports no longer have ends only after it stayed missing for
// Options.MissingWait, which is counted in memory. It is a periodic job and not an Action of a Machine: one question takes all the
// groups of an environment.
package observedreplicagroupjob
