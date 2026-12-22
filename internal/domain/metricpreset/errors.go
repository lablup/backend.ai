package metricpreset

import "github.com/lablup/backend.ai/internal/domain/errcode"

// StoreDownError says that the metric store cannot be reached or is failing itself: no request,
// no answer, a 5xx other than 503, or no usable data source. Any other upstream error is the
// failure of one query. It unwraps to Err, whose kind sets the status: BadGateway (502), or
// Unavailable (503) when there is no usable data source.
type StoreDownError struct{ Err *errcode.Error }

func (e *StoreDownError) Error() string { return e.Err.Error() }

// Unwrap returns Err.
func (e *StoreDownError) Unwrap() error { return e.Err }

// QueryRefused is the error of a query that cannot run.
func QueryRefused(msg string) error { return invalid(errcode.Read, msg) }

// Upstream is the error of a metric store that failed one query. It answers 502.
func Upstream(msg string, cause error) *errcode.Error {
	return errcode.NewEntity(Type(), errcode.Read, errcode.BadGateway).WithMsg(msg).Wrap(cause)
}

// StoreDown is the error of a metric store that cannot be reached or is failing itself.
func StoreDown(msg string, cause error) error {
	return &StoreDownError{Err: Upstream(msg, cause)}
}

// StoreNotConfigured is the error of an installation with no default metric data source. It
// answers 503.
func StoreNotConfigured() error {
	return &StoreDownError{Err: errcode.NewEntity(Type(), errcode.Read, errcode.Unavailable).WithMsg("the metric store is not configured")}
}

// StoreUnusable is the error of a default metric data source that no plugin can query. It answers
// 503.
func StoreUnusable(cause error) error {
	return &StoreDownError{Err: errcode.NewEntity(Type(), errcode.Read, errcode.Unavailable).WithMsg("the metric data source cannot be used").Wrap(cause)}
}
