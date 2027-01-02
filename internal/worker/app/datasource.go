package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/secret"
	workerdatasource "github.com/lablup/backend.ai/internal/store/worker/datasource"
)

// dataSources are the data sources of the worker: the queries of the default metric data source and
// the creation of the one of -metric-store-url.
type dataSources struct {
	store   *workerdatasource.Store
	metrics *datasourceplugin.DefaultMetrics
	// plugins are the registered kinds.
	plugins *datasourceplugin.Registry
	// bootstrap is the data source of -metric-store-url, nil with none.
	bootstrap *datasource.Bootstrap
	// retry is the gap between two attempts of the routine.
	retry time.Duration
}

// dataSourceDeps are what newDataSources takes.
type dataSourceDeps struct {
	pool      *pgxpool.Pool
	secrets   *secret.Pool
	bootstrap *datasource.Bootstrap
	retry     time.Duration
}

func newDataSources(d dataSourceDeps) (dataSources, error) {
	store, err := workerdatasource.New(d.pool, d.secrets)
	if err != nil {
		return dataSources{}, err
	}
	registry := datasourceplugin.NewRegistry()
	prometheus, err := datasourceprometheus.NewProvider(datasourceprometheus.Options{Timeout: metricQueryTimeout})
	if err != nil {
		return dataSources{}, err
	}
	if err := datasourceplugin.Register(registry, prometheus); err != nil {
		return dataSources{}, err
	}
	metrics, err := datasourceplugin.NewDefaultMetrics(store, registry)
	if err != nil {
		return dataSources{}, err
	}
	return dataSources{store: store, metrics: metrics, plugins: registry, bootstrap: d.bootstrap, retry: d.retry}, nil
}

// Name implements routine.Routine.
func (dataSources) Name() string { return "default data source" }

// Run creates the data source of -metric-store-url when the metrics have no default one, and with
// no address warns when there is none. A failure does not stop the worker: it is tried again every
// retry, until the metrics have a default data source. A warning is logged when the state or the
// cause of a failure changes, not on every attempt.
func (d dataSources) Run(ctx context.Context) error {
	var last attempt
	for {
		state, err := d.ensure(ctx)
		if state == ensureDone || ctx.Err() != nil {
			return nil
		}
		last = d.report(ctx, last, state, err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(d.retry):
		}
	}
}

// attempt is what a warning of the routine tells apart.
type attempt struct {
	state ensureState
	cause string
}

// report logs what the attempt left, a warning when it differs from last and a debug message
// when it does not, and returns it.
func (d dataSources) report(ctx context.Context, last attempt, state ensureState, err error) attempt {
	next := attempt{state: state}
	if err != nil {
		next.cause = causeOf(err)
	}
	if next == last {
		slog.DebugContext(ctx, logTryingAgain, "retry", d.retry, "error", err)
	} else {
		d.warn(ctx, state, err)
	}
	return next
}

// causeOf is the part of err that stays the same between attempts that fail for one reason: the
// code and the message of a database error, and a network error without its addresses. A DNS
// error is told apart first: its message holds the local port of the query.
func causeOf(err error) string {
	if e, ok := errors.AsType[*net.DNSError](err); ok {
		return fmt.Sprintf("lookup %s: timeout=%t not_found=%t temporary=%t", e.Name, e.IsTimeout, e.IsNotFound, e.IsTemporary)
	}
	if e, ok := errors.AsType[*pgconn.PgError](err); ok {
		return e.Code + " " + e.Message
	}
	if e, ok := errors.AsType[*net.OpError](err); ok {
		return e.Op + " " + causeOf(e.Err)
	}
	return err.Error()
}

// warn logs the state an attempt left.
func (d dataSources) warn(ctx context.Context, state ensureState, err error) {
	switch state {
	case ensureNameTaken:
		slog.WarnContext(ctx, datasourceplugin.LogNameTaken, "signal", d.bootstrap.Signal, "name", d.bootstrap.Name, "retry", d.retry)
	case ensureFailed:
		slog.WarnContext(ctx, "the default metric data source was not checked or created, trying again", "retry", d.retry, "error", err)
	case ensureDone:
	}
}

// logTryingAgain is the debug message of an attempt that left the state as it was.
const logTryingAgain = "the default metric data source is still missing, trying again"

// ensureState is what an attempt of the routine left.
type ensureState int

const (
	// ensureDone leaves nothing to do.
	ensureDone ensureState = iota
	// ensureNameTaken is a data source of the name of the bootstrap that is not the default.
	ensureNameTaken
	// ensureFailed is an attempt that returned an error.
	ensureFailed
)

// ensure makes one attempt.
func (d dataSources) ensure(ctx context.Context) (ensureState, error) {
	if d.bootstrap != nil {
		done, err := datasourceplugin.EnsureDefault(ctx, d.store, *d.bootstrap)
		switch {
		case err != nil:
			return ensureFailed, err
		case !done:
			return ensureNameTaken, nil
		}
		return ensureDone, nil
	}
	_, found, err := d.store.Default(ctx, datasource.SignalMetric)
	if err != nil && !found {
		return ensureFailed, err
	}
	if !found {
		slog.WarnContext(ctx, "metric store is not configured: the auto scaling rules of the deployments fail until -metric-store-url is set")
	}
	return ensureDone, nil
}
