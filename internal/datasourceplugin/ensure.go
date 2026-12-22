package datasourceplugin

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/lablup/backend.ai/internal/domain/datasource"
)

// Creator reads and creates the default data sources. The data source stores implement it.
type Creator interface {
	Reader
	// EnsureDefault creates b as the default data source of its signal when there is none and
	// reports whether it did.
	EnsureDefault(ctx context.Context, b datasource.Bootstrap) (bool, error)
}

// EnsureDefault creates b as the default data source of its signal when there is none, logs what
// it found and reports whether the signal has a default data source. It has none when a data
// source of the name of b exists and is not the default.
func EnsureDefault(ctx context.Context, c Creator, b datasource.Bootstrap) (bool, error) {
	created, err := c.EnsureDefault(ctx, b)
	if err != nil {
		return false, fmt.Errorf("create the default %s data source: %w", b.Signal, err)
	}
	if created {
		slog.InfoContext(ctx, LogCreated, "signal", b.Signal, "name", b.Name)
		return true, nil
	}
	_, found, err := c.Default(ctx, b.Signal)
	switch {
	case found:
		slog.InfoContext(ctx, LogExists, "signal", b.Signal)
		return true, nil
	case err != nil:
		return false, fmt.Errorf("read the default %s data source: %w", b.Signal, err)
	}
	slog.WarnContext(ctx, LogNameTaken, "signal", b.Signal, "name", b.Name)
	return false, nil
}

// The messages of EnsureDefault.
const (
	LogCreated   = "created the default data source"
	LogExists    = "the default data source exists, the address of the start-up is not used"
	LogNameTaken = "the default data source was not created: a data source of this name exists and is not the default"
)
