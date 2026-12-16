// Package kernelgroup holds the rows under a kernel group as the layers exchange them: the
// environment variables, the requested resource slots and the virtual folder mounts, the
// filters and orders of their searches, and the operation the gate decides. The kernel group
// itself is a field of the session and stays in internal/domain/session. It reads no database.
package kernelgroup
