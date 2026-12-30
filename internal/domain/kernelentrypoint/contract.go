package kernelentrypoint

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The environment variables of the entrypoint. A list of numbers or names is comma separated.
const (
	EnvUID            = "BACKENDAI_UID"
	EnvGID            = "BACKENDAI_GID"
	EnvDataGID        = "BACKENDAI_DATA_GID"
	EnvAdditionalGIDs = "BACKENDAI_ADDITIONAL_GIDS"
	EnvUseSudo        = "BACKENDAI_USE_SUDO"
	EnvPreopenPorts   = "BACKENDAI_PREOPEN_PORTS"
	EnvStartupCommand = "BACKENDAI_STARTUP_COMMAND"
	EnvSessionType    = "BACKENDAI_SESSION_TYPE"
	EnvRuntimePath    = "BACKENDAI_RUNTIME_PATH" // the label `ai.backend.runtime-path`
	EnvApps           = "BACKENDAI_APPS"         // JSON []App
	EnvMounts         = "BACKENDAI_MOUNTS"       // JSON []Mount
	EnvReadinessPort  = "BACKENDAI_READINESS_PORT"
	EnvBootstrapDir   = "BACKENDAI_BOOTSTRAP_DIR"
	// EnvStopTimeout holds the whole seconds the children have to end after an end signal. It
	// has to be shorter than the termination grace period of the container.
	EnvStopTimeout = "BACKENDAI_STOP_TIMEOUT"
	// EnvUserEnvironNames holds the names of the variables the user set. The script of the image,
	// which runs as root, does not get them. It is required, empty for none, and holds no name of
	// the contract.
	EnvUserEnvironNames = "BACKENDAI_USER_ENVIRON_NAMES"
)

// EnvNames returns every variable of the contract.
func EnvNames() []string {
	return []string{
		EnvUID, EnvGID, EnvDataGID, EnvAdditionalGIDs, EnvUseSudo, EnvPreopenPorts, EnvStartupCommand,
		EnvSessionType, EnvRuntimePath, EnvApps, EnvMounts, EnvReadinessPort, EnvBootstrapDir, EnvStopTimeout, EnvUserEnvironNames,
	}
}

// The values without a variable.
const (
	DefaultID            = 1000
	DefaultReadinessPort = 2000
	DefaultBootstrapDir  = "/etc/backend.ai/bootstrap"
	DefaultStopTimeout   = 10 * time.Second
)

// The exit codes. A process ended by a signal exits with ExitSignalBase plus its number.
const (
	ExitOK         = 0
	ExitFailure    = 1
	ExitUsage      = 2
	ExitSignalBase = 128
	// The command of the kernel cannot be run, or is not found, as a shell tells it.
	ExitNotExecutable = 126
	ExitNotFound      = 127
)

// SessionType is the type of the session of the kernel.
type SessionType string

const (
	SessionInteractive SessionType = "interactive"
	SessionBatch       SessionType = "batch"
	SessionInference   SessionType = "inference"
)

// App is an app of the image with its ports.
type App struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Ports    []int  `json:"ports"`
}

// MountKind tells what the entrypoint expects of a mounted directory (BEP-1099).
type MountKind string

const (
	MountVFolder       MountKind = "vfolder"
	MountUserDirectory MountKind = "user-directory"
)

// Mount is one mounted directory.
type Mount struct {
	Path string    `json:"path"`
	Kind MountKind `json:"kind"`
}

// TerminationLog is the file whose content is the termination message of the container.
const TerminationLog = "/dev/termination-log"

// MismatchPrefix begins the termination message of a kernel that did not start because a mounted
// directory is not as expected. The kind of the mount follows it, so that the kind stays in a
// message that is cut.
const MismatchPrefix = "mount-mismatch "

// MismatchMessage is the termination message for the mount and why it was refused. The user can
// write the termination message, so a reader takes no more than the kind from it.
func MismatchMessage(m Mount, why string) string {
	return MismatchPrefix + string(m.Kind) + " " + m.Path + ": " + why
}

// Result is what a command of the entrypoint prints.
type Result struct {
	Success bool   `json:"success"`
	Reason  string `json:"reason,omitempty"`
	// Apps is the answer of the list of apps.
	Apps []RunningApp `json:"apps,omitempty"`
}

// Config is what the variables of the contract say.
type Config struct {
	UID              uint32 // never 0
	MainGID          uint32 // never 0: the data gid, else the gid
	DataGID          uint32 // the group of the vfolders, 0 for none
	SupplementaryGID []uint32
	UseSudo          bool
	StartupCommand   string // empty for none
	ReadinessPort    uint16
	BootstrapDir     string
	StopTimeout      time.Duration
	UserEnvironNames []string
	PreopenPorts     []uint16 // the ports whose servers the user runs
	SessionType      SessionType
	RuntimePath      string
	Apps             []App
	Mounts           []Mount
}

// Parse reads the Config from the variables, as os.LookupEnv gives them.
func Parse(lookup func(string) (string, bool)) (Config, error) {
	names, ok := lookup(EnvUserEnvironNames)
	if !ok {
		return Config{}, fmt.Errorf("%s is not set", EnvUserEnvironNames)
	}
	for _, name := range splitList(names) {
		if slices.Contains(EnvNames(), name) {
			return Config{}, fmt.Errorf("%s names %s, a variable of the entrypoint", EnvUserEnvironNames, name)
		}
	}
	getenv := func(name string) string {
		value, _ := lookup(name)
		return value
	}
	p := parser{getenv: getenv}
	c := Config{
		UID:              p.id(EnvUID, DefaultID),
		UseSudo:          getenv(EnvUseSudo) == "true",
		StartupCommand:   getenv(EnvStartupCommand),
		ReadinessPort:    DefaultReadinessPort,
		BootstrapDir:     DefaultBootstrapDir,
		StopTimeout:      DefaultStopTimeout,
		UserEnvironNames: splitList(names),
		SessionType:      SessionType(getenv(EnvSessionType)),
		RuntimePath:      getenv(EnvRuntimePath),
	}
	gid := p.id(EnvGID, DefaultID)
	c.MainGID = gid
	others := splitList(getenv(EnvAdditionalGIDs))
	if getenv(EnvDataGID) != "" {
		c.DataGID = p.id(EnvDataGID, 0)
		c.MainGID = p.id(EnvDataGID, gid)
		others = append(others, strconv.FormatUint(uint64(gid), 10))
	}
	for _, text := range others {
		// Group 0 is never given to the user.
		if g := p.number(EnvAdditionalGIDs, text); g != 0 && g != c.MainGID && !slices.Contains(c.SupplementaryGID, g) {
			c.SupplementaryGID = append(c.SupplementaryGID, g)
		}
	}
	if text := getenv(EnvReadinessPort); text != "" {
		port, err := strconv.ParseUint(text, 10, 16)
		if err != nil || port == 0 {
			return Config{}, fmt.Errorf("%s is not a port: %q", EnvReadinessPort, text)
		}
		c.ReadinessPort = uint16(port)
	}
	for _, text := range splitList(getenv(EnvPreopenPorts)) {
		port, err := strconv.ParseUint(text, 10, 16)
		if err != nil || port == 0 {
			return Config{}, fmt.Errorf("%s is not a list of ports: %q", EnvPreopenPorts, text)
		}
		c.PreopenPorts = append(c.PreopenPorts, uint16(port))
	}
	if text := getenv(EnvStopTimeout); text != "" {
		seconds, err := strconv.ParseUint(text, 10, 16)
		if err != nil || seconds == 0 {
			return Config{}, fmt.Errorf("%s is not a number of seconds: %q", EnvStopTimeout, text)
		}
		c.StopTimeout = time.Duration(seconds) * time.Second
	}
	if dir := getenv(EnvBootstrapDir); dir != "" {
		c.BootstrapDir = dir
	}
	if text := getenv(EnvApps); text != "" {
		if err := json.Unmarshal([]byte(text), &c.Apps); err != nil {
			return Config{}, fmt.Errorf("read %s: %w", EnvApps, err)
		}
	}
	if text := getenv(EnvMounts); text != "" {
		if err := json.Unmarshal([]byte(text), &c.Mounts); err != nil {
			return Config{}, fmt.Errorf("read %s: %w", EnvMounts, err)
		}
	}
	return c, p.err
}

// parser keeps the first error of the values it reads.
type parser struct {
	getenv func(string) string
	err    error
}

func (p *parser) number(name, text string) uint32 {
	n, err := strconv.ParseUint(text, 10, 31)
	if err != nil && p.err == nil {
		p.err = fmt.Errorf("%s is not an id: %q", name, text)
	}
	return uint32(n)
}

// id returns the value of the variable, or fallback without one and for 0, which is root.
func (p *parser) id(name string, fallback uint32) uint32 {
	if text := p.getenv(name); text != "" {
		if n := p.number(name, text); n != 0 {
			return n
		}
	}
	return fallback
}

func splitList(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == ',' })
}
