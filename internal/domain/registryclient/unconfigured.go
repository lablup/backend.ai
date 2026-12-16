package registryclient

import (
	"context"
	"errors"
)

// ErrUnconfigured is the reason of a call on a server that has no registry client.
var ErrUnconfigured = errors.New("no registry client is configured")

// Unconfigured is the Client of a server with no registry client: a scan stops with a Stop and
// a quota call fails.
type Unconfigured struct{}

// ScanPage stops the scan.
func (Unconfigured) ScanPage(context.Context, ScanRequest) (Page, error) {
	return Page{Stop: &Stop{Code: StopUnconfigured, Message: ErrUnconfigured.Error()}}, nil
}

// Quota fails.
func (Unconfigured) Quota(context.Context, Target) (Quota, error) { return Quota{}, ErrUnconfigured }

// SetQuota fails.
func (Unconfigured) SetQuota(context.Context, Target, int64) error { return ErrUnconfigured }

// DeleteQuota fails.
func (Unconfigured) DeleteQuota(context.Context, Target) error { return ErrUnconfigured }

// Reach fails.
func (Unconfigured) Reach(context.Context, Target) ([]string, bool, error) {
	return nil, false, ErrUnconfigured
}

// DeleteTag fails.
func (Unconfigured) DeleteTag(context.Context, Target, string, string) error { return ErrUnconfigured }
