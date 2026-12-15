// Package imagemachine is the Machine of the image: the purge of lifecycle.Transitions. It
// runs the operations of `store/worker/image` through Store and decides the result of each
// row from the facts they return.
//
//   - begin_purge: a moved image is Done, any other Stale.
//   - purge: an image in `purging` is deleted and Done, any other Stale.
package imagemachine
