package schedulingprofile

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// The entity kinds of the entity extensions a profile selects by name.
const (
	SchedulerKind     entityext.Kind = "scheduler"
	AgentSelectorKind entityext.Kind = "agent_selector"
)

// The names a create takes when the input names no kind.
const (
	DefaultScheduler     = "fifo"
	DefaultAgentSelector = "dispersed"
)

// KindSpec is what the entity kinds define of an entity extension for the code that runs it.
// No code reads one yet: the scheduler and the agent selector are chosen by name.
type KindSpec struct{}

// Kinds are the registries of the schedulers and the agent selectors.
type Kinds struct {
	Schedulers     *entityext.Registry[KindSpec]
	AgentSelectors *entityext.Registry[KindSpec]
}

// schedulerSettings is the settings of every scheduler.
type schedulerSettings struct {
	NumRetriesToSkip *int `json:"num_retries_to_skip,omitempty" description:"Times a session that could not be placed is skipped before the scheduler tries it again. 0 or more."`
}

// agentSelectorSettings is the settings of every agent selector: it has no key.
type agentSelectorSettings struct{}

// NewKinds returns the registries with the kinds main registers: the schedulers fifo, lifo,
// drf and fair-share, and the agent selectors dispersed, concentrated, roundrobin and legacy.
func NewKinds() (Kinds, error) {
	schedulers := entityext.NewRegistry[KindSpec](SchedulerKind)
	shape, err := entityext.NewShape(func(s schedulerSettings) entityext.FieldErrors {
		if s.NumRetriesToSkip != nil && *s.NumRetriesToSkip < 0 {
			return entityext.FieldErrors{{Path: "num_retries_to_skip", Rule: "min", Msg: "must be 0 or more"}}
		}
		return nil
	})
	if err != nil {
		return Kinds{}, fmt.Errorf("scheduler settings shape: %w", err)
	}
	for _, name := range []entityext.Name{"fifo", "lifo", "drf", "fair-share"} {
		if err := schedulers.Register(entityext.Extension[KindSpec]{
			Name:      name,
			Settings:  shape,
			QueryKeys: []entityext.QueryKey{{Name: "num_retries_to_skip", Type: entityext.KeyInteger}},
		}); err != nil {
			return Kinds{}, err
		}
	}
	selectors := entityext.NewRegistry[KindSpec](AgentSelectorKind)
	empty, err := entityext.NewShape[agentSelectorSettings](nil)
	if err != nil {
		return Kinds{}, fmt.Errorf("agent selector settings shape: %w", err)
	}
	for _, name := range []entityext.Name{"dispersed", "concentrated", "roundrobin", "legacy"} {
		if err := selectors.Register(entityext.Extension[KindSpec]{Name: name, Settings: empty}); err != nil {
			return Kinds{}, err
		}
	}
	return Kinds{Schedulers: schedulers, AgentSelectors: selectors}, nil
}

// Switchables lists the registries for the store of the enabled states.
func (k Kinds) Switchables() []entityext.Switchable {
	return []entityext.Switchable{k.Schedulers, k.AgentSelectors}
}
