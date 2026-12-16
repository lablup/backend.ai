// Package storagebackendstore is the store of the storage backend and the storage backend type
// that the API server uses. Both are read only: a service declares them. A method runs one
// operation as one transaction through internal/store/api/pipeline.
//
//   - Get, BulkGet and GlobalSearch of a backend are one line each that calls
//     internal/store/api/standard with backendRows. GetType, BulkGetType and SearchTypes do the
//     same for a backend type with typeRows.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package storagebackendstore
