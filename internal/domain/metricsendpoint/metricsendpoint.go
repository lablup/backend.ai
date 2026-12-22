package metricsendpoint

import (
	"fmt"
	"unicode/utf8"
)

const (
	// MaxPathLength is the length of the path of a metrics endpoint at most.
	MaxPathLength = 1024
	maxPortNumber = 65535
)

// Endpoint is where the metrics of a replica are read.
type Endpoint struct {
	Port int32
	Path string
}

// Check returns an error for a port or a path out of range.
func (e Endpoint) Check() error {
	if e.Port < 1 || e.Port > maxPortNumber {
		return fmt.Errorf("the port of metricsEndpoint is 1 to %d", maxPortNumber)
	}
	if n := utf8.RuneCountInString(e.Path); n < 1 || n > MaxPathLength {
		return fmt.Errorf("the path of metricsEndpoint is 1 to %d characters", MaxPathLength)
	}
	return nil
}
