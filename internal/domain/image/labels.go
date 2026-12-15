package image

import (
	"fmt"
	"strconv"
	"strings"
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
		name, after, ok := strings.Cut(rest, ":")
		if !ok || !isWord(name) {
			return fmt.Errorf("invalid service-ports format")
		}
		proto, after, ok := strings.Cut(after, ":")
		if !ok || !isWord(proto) {
			return fmt.Errorf("invalid service-ports format")
		}
		cut, err := cutPorts(after)
		if err != nil {
			return err
		}
		rest = cut.rest
		if proto == "pty" {
			continue
		}
		if !servicePortProtocol(proto) {
			return fmt.Errorf("unsupported service port protocol: %s", proto)
		}
		for _, p := range cut.ports {
			if err := checkServicePort(p, used); err != nil {
				return err
			}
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

// portCut is the ports of one service port and the rest of the list after the comma that
// ends it.
type portCut struct {
	ports []int
	rest  string
}

// cutPorts reads the ports of one service port from the start of s.
func cutPorts(s string) (portCut, error) {
	errFormat := fmt.Errorf("invalid service-ports format")
	var list, rest string
	if strings.HasPrefix(s, "[") {
		inner, after, ok := strings.Cut(s[1:], "]")
		if !ok {
			return portCut{}, errFormat
		}
		list, rest = inner, after
	} else {
		i := strings.IndexByte(s, ',')
		if i < 0 {
			list, rest = s, ""
		} else {
			list, rest = s[:i], s[i:]
		}
	}
	var ports []int
	for p := range strings.SplitSeq(list, ",") {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p == "" || p[0] == '+' || p[0] == '-' {
			return portCut{}, errFormat
		}
		ports = append(ports, n)
	}
	switch {
	case rest == "":
	case rest[0] == ',':
		rest = rest[1:]
		if rest == "" {
			return portCut{}, errFormat
		}
	default:
		return portCut{}, errFormat
	}
	return portCut{ports: ports, rest: rest}, nil
}

func isWord(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}
