// Package vfoldermachine is the Machine of the vfolder. Its Actions ask the Storage Proxy to make,
// copy and delete the folder of a vfolder and to report a running operation again, and its Steps
// move the vfolder by the report: creating to ready or failed, then the purge.
package vfoldermachine
