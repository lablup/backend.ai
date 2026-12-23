// Package agentmetric holds the types and the pure rules of a PromQL query of node metrics
// (BEP-1097): the scope, what the permission decision grants and the conditions the server adds
// to every series selector. It does not parse PromQL (internal/service/metricquery), open a
// transaction or run SQL.
//
// The permission is the READ of agents:
//
//   - agent: the READ of that agent.
//   - resource group: the READ of agents in the resource group.
//   - global: a superadmin and a monitor.
//
// Every query leaves out the series of a session and of a project, and the resource group and
// global scopes leave out the series of no agent.
package agentmetric
