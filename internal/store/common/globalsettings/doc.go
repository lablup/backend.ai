// Package globalsettings reads the global values (`global_settings`, BEP-1108) in the
// transaction of the caller, so an operation of either server reads them beside what it
// writes. Nothing keeps them in memory. The package decides no permission and records no audit
// entry.
//
// The table holds the one row the migrations create. A table with no row is an error: no
// default stands in for it.
package globalsettings
