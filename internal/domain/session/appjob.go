package session

import (
	"strings"
	"time"
	"unicode"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// MaxAppErrorSize is the most characters of the reason a failed request keeps.
const MaxAppErrorSize = 4096

// The shortest values of a request that a reason may not hold: a shorter one is part of
// ordinary text. Without the white space the words of a text run together, so it takes more.
const (
	minHiddenValue       = 4
	minHiddenJoinedValue = 8
)

// AppJob is a running request with what the worker needs to pass it to its kernel.
type AppJob struct {
	ID        AppRequestID
	SessionID entity.SessionID
	KernelID  entity.KernelID
	// EnvironmentID is the execution environment of the agent of the kernel, nil for none.
	EnvironmentID *entity.ExecutionEnvironmentID
	AppName       string
	Operation     AppOperation
	Arguments     []AppArgument
	Environ       map[string]string
	// Replaced means the kernel is no longer a current kernel of its session.
	Replaced     bool
	SessionState State
	KernelState  State
	// Running is how long ago the request became running, by the clock of the database.
	Running time.Duration
	// Unreadable means the arguments or the environment variables do not decode.
	Unreadable bool
}

// Refusal is why the request is not passed to its kernel, empty when it is.
func (j AppJob) Refusal() string {
	ended := func(s State) bool { return s == StateTerminating || s.Finished() }
	switch {
	case j.Unreadable:
		return "the request cannot be read"
	case ended(j.SessionState):
		return "the session has ended"
	case j.Replaced:
		return "the kernel of the request was replaced"
	case ended(j.KernelState):
		return "the kernel has ended"
	}
	return ""
}

// Values are the values of the arguments and of the environment variables, which may be
// secrets.
func (j AppJob) Values() []string {
	var out []string
	for _, a := range j.Arguments {
		out = append(out, a.Values...)
	}
	for _, v := range j.Environ {
		out = append(out, v)
	}
	return out
}

// HoldsAppValue reports whether text holds value, as it is or with the white space, control and
// format characters of both left out, so a value split by them is found too. A value is looked
// for as it is from 4 bytes, and without them from 8 bytes.
func HoldsAppValue(text, value string) bool {
	if len(value) >= minHiddenValue && strings.Contains(text, value) {
		return true
	}
	bare := joined(value)
	return len(bare) >= minHiddenJoinedValue && strings.Contains(joined(text), bare)
}

// joined is text without its white space, control and format characters.
func joined(text string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsSpace(c) || unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return -1
		}
		return c
	}, text)
}
