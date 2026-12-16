// Package scanstore is the store of the scan of a container registry namespace that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline: the gate decides, the body reads, calls the rule functions of
// internal/domain/registrynamespace and writes, and the audit record of a write commits with
// it. There is no service layer.
//
//   - Get is a pipeline.Read with a rbac.FieldOwnerRequirement: the READ of the namespace of the
//     scan. A scan that does not exist and one whose namespace is refused are the same invalid
//     input for a caller that is not a superadmin.
//   - Request is a pipeline.Write decided as the UPDATE of the namespace. It reads the
//     namespace and its server under a share lock, so a purge request waits: a namespace or
//     server that is not ready, a type with no scan and a type whose entity extension is turned
//     off are conflicts. A scan of the whole namespace answers the unfinished one when there is
//     one (the partial unique index). It writes the scan as pending and its first history row,
//     and wakes the Machine after the commit.
//   - ListByNamespace is a pipeline.ReadNested: one page of the scans under each namespace in
//     one statement, the latest first.
//   - Receive is the Harbor webhook. It makes no gate decision: the caller is the secret,
//     proved by a pipeline.ReadPublic, and only a match runs the pipeline.WriteAsWorker. The
//     namespaces of the harbor2 servers that carry the project of the event are the candidates,
//     and the one whose stored SHA-256 hash the header matches is the namespace; a missing
//     header and a header that matches none are the same unauthorized error. A PUSH_ARTIFACT
//     makes one scan with a reference for each tag, at most
//     registrynamespace.MaxWebhookReferences, in one transaction with the worker as the actor.
//     Each scan reads the namespace again under the share lock and is unauthorized when its hash
//     or project no longer match. The Machine is woken after the commit; any other event is
//     ignored.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package scanstore
