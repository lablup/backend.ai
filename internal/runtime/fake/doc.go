// Package fake is an in-memory runtime of kernels, networks and the images on the disk of the
// agents for tests and for a worker started without a real runtime. Requests are idempotent by
// name, except that a purge of an image already deleted answers No such image. A test changes
// what the runtime reports with the methods of Kernels, Networks and Images.
package fake
