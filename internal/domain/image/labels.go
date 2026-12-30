package image

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
	"unicode"
)

// The label keys the rules read.
const (
	// LabelServicePorts holds the app ports of an image, such as `jupyter:http:8080`.
	LabelServicePorts = "ai.backend.service-ports"
	// LabelAccelerators holds the accelerator types of an image, a comma separated list.
	LabelAccelerators = "ai.backend.accelerators"
)

// The limits of a service port.
const (
	minServicePort = 1025
	maxServicePort = 65534
)

// ParseAccelerators splits a comma separated list of accelerators. An empty text is none.
func ParseAccelerators(list string) []string {
	out := []string{}
	for a := range strings.SplitSeq(list, ",") {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// Accelerators returns the accelerators an image supports: the value of the label
// `ai.backend.accelerators` from the labels an administrator set, or else from the scanned
// labels. A label an administrator set with no value leaves none.
func Accelerators(labels []Label, overrides []LabelOverride) []string {
	for _, o := range overrides {
		if o.Key == LabelAccelerators {
			if o.Value == nil {
				return []string{}
			}
			return ParseAccelerators(*o.Value)
		}
	}
	for _, l := range labels {
		if l.Key == LabelAccelerators {
			return ParseAccelerators(l.Value)
		}
	}
	return []string{}
}

// AcceleratorsColumn is the stored form of Accelerators, a comma separated list.
func AcceleratorsColumn(list []string) string { return strings.Join(list, ",") }

// servicePortProtocols are the protocols a service port takes.
func servicePortProtocol(p string) bool {
	switch p {
	case "tcp", "http", "preopen", "vnc", "rdp":
		return true
	}
	return false
}

func reservedServicePort(p int) bool {
	switch p {
	case 2000, 2001, 2002, 2003, 2200, 7681:
		return true
	}
	return false
}

// CheckServicePorts checks the value of the label `ai.backend.service-ports`: a comma
// separated list of `name:protocol:port` or `name:protocol:[port,port]`. A protocol is one
// of tcp, http, preopen, vnc and rdp, or pty, which is skipped. A port is above 1024 and
// below 65535, is not 2000 to 2003, 2200 or 7681, and belongs to one service port.
func CheckServicePorts(value string) error {
	used := map[int]struct{}{}
	rest := value
	for rest != "" {
		e, err := cutServicePort(rest)
		if err != nil {
			return err
		}
		rest = e.rest
		if err := e.check(used); err != nil {
			return err
		}
	}
	return nil
}

// maxServicePortName is the longest name of an app, in bytes. It is a key of session_apps, and a
// PostgreSQL index row holds about 2700 bytes.
const maxServicePortName = 255

// ServicePort is an app of the label `ai.backend.service-ports`, with the first port of its
// entry.
type ServicePort struct {
	Name     string
	Protocol string
	Port     int32
}

// ServicePorts returns the apps of the value of the label `ai.backend.service-ports` by the
// rules of CheckServicePorts. Unlike it, an entry that breaks a rule is left out and the rest is
// read, so a wrong label of a stored image does not fail its use. A pty entry and a name longer
// than maxServicePortName bytes, which a session cannot keep, are left out too.
func ServicePorts(value string) []ServicePort {
	out := []ServicePort{}
	used := map[int]struct{}{}
	rest := value
	for rest != "" {
		e, err := cutServicePort(rest)
		if err != nil {
			rest = skipServicePort(rest)
			continue
		}
		rest = e.rest
		// A refused entry takes none of its ports.
		taken := maps.Clone(used)
		if e.protocol == "pty" || len(e.name) > maxServicePortName || e.check(taken) != nil {
			continue
		}
		used = taken
		out = append(out, ServicePort{Name: e.name, Protocol: e.protocol, Port: int32(e.ports[0])})
	}
	return out
}

// skipServicePort returns the list after its first entry, which has a wrong format. The commas in
// a closed bracket of the entry do not end it; a bracket that is not closed ends at its first comma.
func skipServicePort(list string) string {
	head, rest, _ := strings.Cut(list, ",")
	if !strings.Contains(head, "[") || strings.Contains(head, "]") {
		return rest
	}
	inside, after, closed := strings.Cut(rest, "]")
	if !closed || strings.Contains(inside, "[") {
		return rest
	}
	_, rest, _ = strings.Cut(after, ",")
	return rest
}

// serviceEntry is one service port of the list and the rest of the list after the comma that
// ends it.
type serviceEntry struct {
	name     string
	protocol string
	ports    []int
	rest     string
}

// check checks the protocol and the ports of the entry, and adds its ports to used.
func (e serviceEntry) check(used map[int]struct{}) error {
	if e.protocol == "pty" {
		return nil
	}
	if !servicePortProtocol(e.protocol) {
		return fmt.Errorf("unsupported service port protocol: %s", e.protocol)
	}
	for _, p := range e.ports {
		if err := checkServicePort(p, used); err != nil {
			return err
		}
	}
	return nil
}

func checkServicePort(p int, used map[int]struct{}) error {
	switch {
	case reservedServicePort(p):
		return fmt.Errorf("the service ports 2000 to 2003, 2200 and 7681 are reserved for internal use")
	case p < minServicePort:
		return fmt.Errorf("the service port number %d must be larger than 1024", p)
	case p > maxServicePort:
		return fmt.Errorf("the service port number %d must be smaller than 65535", p)
	}
	if _, ok := used[p]; ok {
		return fmt.Errorf("the port %d is already used by another service port", p)
	}
	used[p] = struct{}{}
	return nil
}

// cutServicePort reads one service port from the start of s.
func cutServicePort(s string) (serviceEntry, error) {
	errFormat := fmt.Errorf("invalid service-ports format")
	name, after, ok := strings.Cut(s, ":")
	if !ok || !isWord(name) {
		return serviceEntry{}, errFormat
	}
	protocol, after, ok := strings.Cut(after, ":")
	if !ok || !isWord(protocol) {
		return serviceEntry{}, errFormat
	}
	var list, rest string
	if strings.HasPrefix(after, "[") {
		inner, tail, ok := strings.Cut(after[1:], "]")
		if !ok {
			return serviceEntry{}, errFormat
		}
		list, rest = inner, tail
	} else {
		i := strings.IndexByte(after, ',')
		if i < 0 {
			list, rest = after, ""
		} else {
			list, rest = after[:i], after[i:]
		}
	}
	var ports []int
	for p := range strings.SplitSeq(list, ",") {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p == "" || p[0] == '+' || p[0] == '-' {
			return serviceEntry{}, errFormat
		}
		ports = append(ports, n)
	}
	switch {
	case rest == "":
	case rest[0] == ',':
		rest = rest[1:]
	default:
		return serviceEntry{}, errFormat
	}
	return serviceEntry{name: name, protocol: protocol, ports: ports, rest: rest}, nil
}

func isWord(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			return false
		}
	}
	return true
}
