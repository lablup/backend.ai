// Package secretfile reads the `secret-encryption` config from its file. The app packages of the
// manager and the worker import it and a store does not: a test of a package that reads a file
// registers the whole schema (`tools/dbuses`).
package secretfile
