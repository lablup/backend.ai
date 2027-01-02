// Package logquerystore is the store of the queries of session logs (BEP-1103) that the API
// server uses. It reads only: it decides the permission of a query and reads the log data
// sources the query reads. A read records no audit entry.
//
//   - AuthorizeSessionLogs decides the READ of sessions the scope of the request needs
//     (internal/domain/sessionlog). A session scope also reads the SessionDefaults: the main
//     kernels of every generation, the creation and the end of the session. It reads the stored
//     output (kernels.container_log) of the kernels of the input, or of the main kernels, that
//     are of the session. With any, no log data source is read. The outputs of two or more kernels
//     over Request.MaxStoredBytes are refused (400) before they are read.
//   - A user with no READ of sessions in a user, project or domain scope reads the sessions of
//     the scope that lived between Since and Until, decided page by page from the newest. More
//     than MaxSessions readable sessions, and more than MaxScanned sessions to decide, are
//     refused (400). No readable session is a partial Grant with none, not a refusal, as for a
//     scope that does not exist.
//   - A user, project or domain scope also decides the READ of deployments
//     (pipeline.SecondAuthorizer), in the same transaction, with or without a deployment left:
//     with the READ in the scope every deployment, else the readable ones with replicas without a
//     session. Only the latter count with the sessions against MaxSessions.
//   - The global scope is for a superadmin and a monitor.
//   - With replicas in the request, the decision also reads what tells their lines
//     (Grant.Replicas). It decides no permission on them: they only narrow the query.
//   - ReplicasOfLines reads the replicas of the lines of a page in one statement, in a
//     transaction that decides the request again with pipeline.Authorize, as AuthorizeSessionLogs
//     does. A refused decision is its error; a scope that narrows leaves out the replicas of what
//     is no longer readable.
//   - The data sources are every registered one of the signal log, as a node keeps only its
//     current link: the store of an earlier run of a session is not recorded. None is an empty
//     list, not an error.
//
// pipeline.Authorize decides every scope. The decision of the scope, that of each session and
// the reads of the data sources, secrets included, are one transaction. A refused query reads no
// data source. A secret that cannot be read is datasource.Source.Err, not an error of the
// decision.
//
// It imports internal/domain, internal/store/common and internal/store/api.
package logquerystore
