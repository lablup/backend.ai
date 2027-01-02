package app

import (
	"context"
	"io"
	"log/slog"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/secret"
)

// Run is run for the tests.
func Run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	return run(ctx, args, process{getenv: getenv, stderr: stderr, log: slog.New(slog.NewTextHandler(stderr, nil))})
}

// SetupLogger is setupLogger for the tests.
func SetupLogger(w io.Writer) *slog.Logger { return setupLogger(w) }

// RunWithLogger is run with the given logger and no environment.
func RunWithLogger(ctx context.Context, args []string, stderr io.Writer, log *slog.Logger) int {
	return run(ctx, args, process{getenv: func(string) string { return "" }, stderr: stderr, log: log})
}

// funcLoop is a loop of a name and a function for the tests.
type funcLoop struct {
	name string
	run  func(ctx context.Context) error
}

func (f funcLoop) Name() string { return f.name }

func (f funcLoop) Run(ctx context.Context) error { return f.run(ctx) }

// AddReconciler adds a loop to the reconcilers before Start.
func (w *Worker) AddReconciler(f func(ctx context.Context) error) {
	w.reconcilers = append(w.reconcilers, funcLoop{name: "reconciler", run: f})
}

// AddRuntime adds a loop to the runtimes before Start.
func (w *Worker) AddRuntime(f func(ctx context.Context) error) {
	w.runtimes = append(w.runtimes, funcLoop{name: "runtime", run: f})
}

// Routines returns the names of the routines New registered.
func Routines(w *Worker) []string { return w.rec.Routines() }

// Machines returns the entity types whose Machine New registered.
func Machines(w *Worker) []entity.Type { return w.rec.Types() }

// MachineSlot is what a machine slot says about its table.
type MachineSlot struct {
	Table string
	Type  entity.Type
	Built bool
	// Fields are the types of the field Machines the slot registers beside its own.
	Fields []entity.Type
}

// MachineSlots returns the slots of machines.go.
func MachineSlots() []MachineSlot {
	var out []MachineSlot
	for _, s := range machineSlots() {
		slot := MachineSlot{Table: s.table(), Type: s.entityType(), Built: s.built()}
		if f, ok := s.(fieldMachines); ok {
			slot.Fields = f.fieldTypes()
		}
		out = append(out, slot)
	}
	return out
}

// SecretPool returns the secret pool of the completed options.
func SecretPool(c Completed) *secret.Pool { return c.secrets }

// ParseOptions is parseOptions for the tests.
func ParseOptions(args []string) (Options, error) {
	return parseOptions(args, func(string) string { return "" }, io.Discard)
}

// KeyIO is what RunStorageProxyKey takes from the operating system.
type KeyIO struct {
	Getenv         func(string) string
	Stdout, Stderr io.Writer
}

// RunStorageProxyKey is runStorageProxyKey for the tests.
func RunStorageProxyKey(ctx context.Context, args []string, p KeyIO) int {
	return runStorageProxyKey(ctx, args, keyProcess{getenv: p.Getenv, stdout: p.Stdout, stderr: p.Stderr})
}

// RecheckKinds is recheckKinds for the tests.
func RecheckKinds() (*authplugin.Registry, error) { return recheckKinds() }

// Runtimes returns the names of the routines the worker runs beside the reconcilers.
func Runtimes(w *Worker) []string {
	names := make([]string, len(w.runtimes))
	for i, r := range w.runtimes {
		names[i] = r.Name()
	}
	return names
}
