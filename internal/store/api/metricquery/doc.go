// Package metricquerystore is the store of the PromQL queries of session and node metrics
// (BEP-1097) that the API server uses. It reads only: it decides the permission of a query and
// reads the data source the query runs on. A read records no audit entry.
//
//   - AuthorizeSessions decides the READ of sessions the scope of the request needs
//     (internal/domain/sessionmetric) and resolves the data source in the transaction of the
//     decision. A session, deployment or agent scope takes the data source its nodes are linked
//     to, the default one for a node with none, and refuses two or more. The nodes of a session
//     and a deployment are those of every kernel they had, terminated ones included; a deployment
//     counts the kernels that ran between Request.From and Request.To.
//   - A user with no READ of sessions in a user, project or domain scope reads the sessions of
//     the scope that lived between From and To, decided page by page from the newest until
//     MaxSessions+1 are allowed. More than MaxScanned sessions to decide is refused. No readable
//     session is a partial Grant with none, not a refusal, as for a scope that does not exist;
//     a scope over MaxScanned is refused even then. A deployment with no node in that
//     time takes the data source of the request, else the default one.
//   - A user, project or domain scope also decides the READ of deployments
//     (pipeline.SecondAuthorizer), in the same transaction, with or without a deployment left:
//     with the READ in the scope every deployment, else the readable ones with replicas without a
//     session. Only the latter count with the sessions against the limit of the ids. A deployment scope
//     reads the nodes of its replicas without a session too (replicas.agent_id).
//   - AuthorizeAgents decides the READ of agents (internal/domain/agentmetric): the READ of the
//     agent, the READ of agents in the resource group, and for the global scope a superadmin or a
//     monitor. An agent scope takes the data source of its agent; the others take that of the
//     request, else the default one.
//
// pipeline.Authorize decides every scope. The decision of the scope, that of each session and
// the read of the connection of the data source, secret included, are one transaction. The
// connection is read through the DataSources the package declares (the data source store
// implements it). A refused query reads none. A secret that cannot be read is
// datasource.Source.Err, not an error of the decision.
//
// It imports internal/domain, internal/store/common and internal/store/api.
package metricquerystore
