package logquery

import "github.com/lablup/backend.ai/internal/domain/metric"

// The labels the logs of a session have, named as those of its metrics.
const (
	LabelDomain                = metric.LabelDomain
	LabelProject               = metric.LabelProject
	LabelUser                  = metric.LabelUser
	LabelDeployment            = metric.LabelDeployment
	LabelSession               = metric.LabelSession
	LabelKernel                = metric.LabelKernel
	LabelSessionlessDeployment = metric.LabelSessionlessDeployment
)
