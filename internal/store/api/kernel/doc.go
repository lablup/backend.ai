// Package kernelstore is the store of the kernel search the API server uses. The kernel is a
// field of the session, and its get and its list under a session are served by the session store;
// this store serves the searches that cross sessions. A method runs one operation as one
// transaction through internal/store/api/pipeline: the gate decides, the body reads, and a read
// records no audit entry. There is no service layer.
//
//   - Search reads one page of every kernel under the global READ of the sessions.
//   - SearchOfAgent reads one page of the kernels of agents under the READ of the sessions in the
//     scope of each agent.
//   - A search with no condition on the state, in any nested filter, returns the current kernels
//     only; a condition on the state returns the kernels of earlier runs too.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package kernelstore
