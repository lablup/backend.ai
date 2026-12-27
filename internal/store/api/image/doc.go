// Package imagestore is the store of the image entity and of its alias field that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline: the gate decides, the body reads, calls the rule functions of
// internal/domain/image and writes, and the audit record of a write commits with it (a read
// has none). There is no service layer.
//
//   - Get, BulkGet, Update, PartialBulkUpdate, SoftDelete, Restore, Purge and their partial
//     bulk forms are one line each that calls internal/store/api/standard with imageRows. An
//     image is never created here: a scan or a session commit makes it.
//     imageRows is a standard.BulkRows: BulkGet reads any number of images with the same
//     number of statements.
//   - Update changes the type, the labels an administrator set (`label_overrides`) and the
//     resource limits (`image_resource_limits`), each list as a whole, and writes the
//     accelerators the labels give. It writes none of the scanned columns. An image whose
//     purge is requested or under way is a conflict.
//   - Restore needs the namespace of the image to be ready. Purge is a request on a soft
//     deleted image; the worker (store/worker/image) removes the row, and its aliases and
//     resource limits go with it.
//   - GlobalSearch is a standard.GlobalSearch with imageRows, a standard.Filler that reads the
//     resource limits of the page. ScopedSearch, PublicSearch and ListUnderNamespaces are
//     pipeline.Read and pipeline.ReadScopeEach types because standard has no search that is
//     not global; moving them is a follow-up when it has. They fill the limits with one more
//     statement. A filter with no `state` returns the ready images only. They leave out the
//     customized images the acting user did not create; a superadmin and a monitor read them
//     all.
//   - SearchOfProject is the search of the images a project may use: the public namespaces and
//     those related to the project and to its domain. It is a pipeline.Read decided by the
//     READ of the project, so the images of a namespace the caller may not read are returned.
//     Filter, order, state and customized images are those of ScopedSearch.
//   - SearchInstalled is the search of the images installed on an agent (`agent_image_relations`),
//     a pipeline.ReadNested: after the READ of the agent, the READ of each image. It filters and
//     orders as GlobalSearch does, leaves out the images the acting user may not read and, as
//     the search does, returns the ready images only for a filter with no `state`.
//   - ListUnderNamespaces is the list of ContainerRegistryNamespace.images: each namespace is
//     decided as a scope on its own, and the list of a refused namespace is empty.
//   - ListAliases is a pipeline.ReadNested: one page of the aliases under each image in one
//     statement. AddAlias and RemoveAlias are pipeline.Write types decided on the image entity
//     type as a whole (a superadmin).
//   - ListSessions is a pipeline.ReadNestedSessions: one page of the sessions that have a kernel group
//     of the image, after the READ of the image and the READ of each session.
//   - GlobalAggregate counts the images in total and by group with the filter of GlobalSearch.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package imagestore
