package appaddress

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// FrontendState is the state an ingress frontend is left in.
type FrontendState string

// The states. An empty one in a Plan is an address to write.
const (
	FrontendPending FrontendState = "pending"
	FrontendApplied FrontendState = "applied"
	FrontendFailed  FrontendState = "failed"
)

// Plan is what one pending ingress frontend is to be written as.
type Plan struct {
	EnvironmentID *entity.ExecutionEnvironmentID
	// Authenticated is a frontend of a group of authenticated use, whose Gateway has its
	// ext_authz settings applied when State is empty.
	Authenticated bool
	// Address has no AllowedOrigins.
	Address Address
	URL     string
	// State, when set, is recorded with Reason and nothing is written.
	State  FrontendState
	Reason string
	// Timeout is the most the requests of the write may take.
	Timeout time.Duration
}

// Write is what writing a Plan gave.
type Write struct {
	Plan   Plan
	State  FrontendState
	Reason string
	// Unreached is a cluster that could not be asked: the write is tried again after the
	// backoff.
	Unreached bool
}

// ReasonUnreached is the reason of a frontend whose cluster could not be asked. The backoff of
// its deployment decides when it is written again, not the recheck time.
const ReasonUnreached = "the request to the cluster failed"
