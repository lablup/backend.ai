package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"time"
	"unsafe"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/secret"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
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

// APIHandler is apiHandler for the tests: the routes of the given tags and schema.
func APIHandler(mounts []func(mux *http.ServeMux, baseURL string, v *validate.Validator), es graphql.ExecutableSchema, auth middleware.Authenticator, v *validate.Validator) http.Handler {
	return apiHandler(apiParts{mounts: mounts, schema: es, auth: auth, validator: v})
}

// APIParts is what APIHandlerFrom builds the handler of /api from.
type APIParts struct {
	Mounts    []func(mux *http.ServeMux, baseURL string, v *validate.Validator)
	Schema    graphql.ExecutableSchema
	Auth      middleware.Authenticator
	Validator *validate.Validator
	Positions middleware.PositionReader
}

// APIHandlerFrom is apiHandler for the tests, with the write positions middleware when
// Positions is set.
func APIHandlerFrom(p APIParts) http.Handler {
	return apiHandler(apiParts{mounts: p.Mounts, schema: p.Schema, auth: p.Auth, validator: p.Validator, positions: p.Positions})
}

// DomainStore returns the domain store the server assembled at Start; it is nil before.
func DomainStore(s *Server) *domainstore.Store { return s.stores.domain }

// PositionReader returns the reader of the write positions the server gave the API, nil
// when there is no standby.
func PositionReader(s *Server) middleware.PositionReader { return s.reader }

// APIPrefix is the path the API lives under.
const APIPrefix = apiPrefix

// MissingStores returns the names of the stores the server did not assemble at Start. It
// reads every field of stores, so a store added later is checked without a change here.
func MissingStores(s *Server) []string {
	var missing []string
	v := reflect.ValueOf(s.stores)
	for i := range v.NumField() {
		if v.Field(i).IsNil() {
			missing = append(missing, v.Type().Field(i).Name)
		}
	}
	return missing
}

// SchemaWithout builds the GraphQL schema of the assembly from the stores of s with the
// named store left out, and returns the error.
func SchemaWithout(s *Server, name string) error {
	st := s.stores
	f := reflect.ValueOf(&st).Elem().FieldByName(name)
	if !f.IsValid() {
		return errors.New("no store " + name)
	}
	reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().SetZero()
	_, err := executableSchema(st, resolver.Options{})
	return err
}

// StoreNames returns the names of the fields of stores that the schema needs: the slots are
// left out, as an empty list of slots builds a schema.
func StoreNames() []string {
	t := reflect.TypeFor[stores]()
	var out []string
	for i := range t.NumField() {
		if t.Field(i).Name != "slots" {
			out = append(out, t.Field(i).Name)
		}
	}
	return out
}

// NodeWait is the wait of the GraphQL node loaders the server was built with.
func NodeWait(s *Server) time.Duration { return s.nodeWait }

// ParseOptions is parseOptions for the tests.
func ParseOptions(args []string) (Options, error) {
	return parseOptions(args, func(string) string { return "" }, io.Discard)
}

// ParseOptionsEnv is parseOptions for the tests, with the environment variables of getenv.
func ParseOptionsEnv(args []string, getenv func(string) string) (Options, error) {
	return parseOptions(args, getenv, io.Discard)
}

// SecretPool returns the secret pool of the completed options.
func SecretPool(c Completed) *secret.Pool { return c.secrets }

// SlotCount is the number of entity slots.
func SlotCount() int { return len(newSlots()) }

// SlotTypes returns the Go type name of every slot.
func SlotTypes() []string {
	var out []string
	for _, s := range newSlots() {
		out = append(out, reflect.TypeOf(s).String())
	}
	return out
}

// holdsStore reports whether the slot has a field besides the emptySlot it embeds.
func holdsStore(sl slot) bool {
	t := reflect.TypeOf(sl).Elem()
	return t.NumField() != 1 || t.Field(0).Type != reflect.TypeFor[emptySlot]()
}

// SlotConnects connects, on a root resolver, a fresh instance and the built instance of each
// slot that holds a store (every slot but an emptySlot), and returns the errors by the type
// of the slot. The built instances are those of the stores s assembled at Start.
func SlotConnects(s *Server) (unbuilt, built map[string]error) {
	unbuilt, built = map[string]error{}, map[string]error{}
	// The slots with no unbuilt state to refuse: three hold a store and give the GraphQL resolver
	// none (REST only, no connect of their own), and managerSlot has no build, its value is filled
	// when it is made.
	noUnbuiltState := map[reflect.Type]bool{
		reflect.TypeFor[managerSlot]():       true,
		reflect.TypeFor[authSlot]():          true,
		reflect.TypeFor[authProviderSlot]():  true,
		reflect.TypeFor[agentResourceSlot](): true,
	}
	for _, sl := range s.stores.slots {
		t := reflect.TypeOf(sl).Elem()
		if !holdsStore(sl) || noUnbuiltState[t] {
			continue
		}
		fresh := reflect.New(t).Interface().(slot)
		unbuilt[t.String()] = fresh.connect(&resolver.Resolver{})
		built[t.String()] = sl.connect(&resolver.Resolver{})
	}
	return unbuilt, built
}

// Streams are what a command run for the tests takes from the operating system.
type Streams struct {
	Getenv         func(string) string
	Stdout, Stderr io.Writer
}

// RunToken is runToken for the tests: it reads the flags in args with the environment of st and
// returns the exit code.
func RunToken(ctx context.Context, args []string, st Streams) int {
	return runToken(ctx, args, tokenProcess{getenv: st.Getenv, stdout: st.Stdout, stderr: st.Stderr, now: time.Now})
}

// RunMigrate is runMigrate for the tests.
func RunMigrate(ctx context.Context, args []string, st Streams) int {
	return runMigrate(ctx, args, migrateProcess{getenv: st.Getenv, stdout: st.Stdout, stderr: st.Stderr})
}
