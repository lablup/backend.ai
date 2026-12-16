// Package credential holds the credential as the layers exchange it and its rules: the kinds
// with the shape of their settings and secret, the input checks, the operations the gate decides,
// the search filter and the link to a container registry server. It does not open a transaction
// or run SQL.
package credential
