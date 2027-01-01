// Package metrictargetstore reads the targets of the metrics of a bare-metal installation
// (BEP-1097) for the API server. It reads with no gate and no acting user
// (pipeline.ReadPublic): the caller is a metric collector, which the handler proves by its
// component token.
//
// A target is of an agent of no kubernetes execution environment, one with no environment
// included, and an agent target is not of an agent observed terminated. A kernel target is a current kernel in the running state. The data source of both is
// the metric data source of the agent, else the default metric one.
package metrictargetstore
