// Package metrictargetsrest serves the targets of the metrics of a bare-metal installation
// (BEP-1097) in the Prometheus HTTP service discovery format, for a Prometheus agent:
//
//	GET /v2/agent-metrics/targets    one target per agent
//	GET /v2/session-metrics/targets  one target per running kernel
//
// They are not operations of a REST tag, so no OpenAPI file declares them. The caller is a
// component, not a user: a server mounts them as open paths and the handler requires the
// component token as `Authorization: Bearer <token>`, compared in constant time. With no token
// configured every request is 401.
//
// A target is the host of the address of the agent with the port of its metrics. An agent whose
// address has no host is left out with a warning. The labels are the ids of BEP-1097 and, when
// there is a data source, `__meta_backendai_data_source_id` and `_name`. No address or secret of
// a data source is answered.
package metrictargetsrest
