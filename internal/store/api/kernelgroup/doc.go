// Package kernelgroupstore is the store of the rows under a kernel group that the API server
// uses: the environment variables, the requested resource slots and the virtual folder
// mounts. The kernel group is a field of the session and its own rows are read by the session
// store. A method runs one operation as one transaction through internal/store/api/pipeline:
// the gate decides, the body reads, and a read has no audit record. There is no service layer.
//
//   - SearchEnvirons, SearchResourceSlots and SearchVFolderMounts read one page of the rows
//     of one kernel group. The kernel group is named by its id alone, so the gate reads its
//     session first (rbac.FieldOwnerRequirement) and asks the READ of the session. A kernel
//     group that does not exist and one the caller may not read answer the same invalid input
//     for a caller that is not a superadmin.
//   - A filter on the slot name of the resource slots takes every string operator: the names
//     are read into the slot type ids they match before the search.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package kernelgroupstore
