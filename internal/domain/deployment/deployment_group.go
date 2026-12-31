package deployment

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// A deployment group holds the components of one service and the order between them
// (BEP-1104).

// Limits of a deployment group.
const (
	MaxDeploymentGroupNameLength      = 64
	MaxDeploymentGroupComponentLength = 63
	// MaxDeploymentGroupComponents is the number of components of a group at most.
	MaxDeploymentGroupComponents = 100
	// DefaultDependencyTimeoutSeconds is how long a component waits for the ones it depends on.
	DefaultDependencyTimeoutSeconds int32 = 7200
)

// ComponentEnvironPrefix starts the names of the environment variables a group gives a
// component for the ones it depends on. A request does not set one.
const ComponentEnvironPrefix = "BACKENDAI_COMPONENT_"

// DeploymentGroupState is the current state of a deployment group.
type DeploymentGroupState string

// The states of a group.
const (
	DeploymentGroupCreating    DeploymentGroupState = "creating"
	DeploymentGroupReady       DeploymentGroupState = "ready"
	DeploymentGroupFailed      DeploymentGroupState = "failed"
	DeploymentGroupTerminating DeploymentGroupState = "terminating"
	DeploymentGroupTerminated  DeploymentGroupState = "terminated"
)

// DeploymentGroupComponentState is the current state of a component.
type DeploymentGroupComponentState string

// The states of a component.
const (
	ComponentWaiting     DeploymentGroupComponentState = "waiting"
	ComponentCreated     DeploymentGroupComponentState = "created"
	ComponentFailed      DeploymentGroupComponentState = "failed"
	ComponentTerminating DeploymentGroupComponentState = "terminating"
	ComponentTerminated  DeploymentGroupComponentState = "terminated"
)

// DeploymentGroupComponentKind is the entity a component is made as.
type DeploymentGroupComponentKind string

// The kinds of a component.
const (
	ComponentDeployment      DeploymentGroupComponentKind = "deployment"
	ComponentModelDeployment DeploymentGroupComponentKind = "model_deployment"
)

// DeploymentGroup is a deployment group as the layers exchange it.
type DeploymentGroup struct {
	ID                       deploymentgroup.DeploymentGroupID
	Name                     string
	ProjectID                entity.ProjectID
	OwnerID                  entity.UserID
	CreatorID                *entity.UserID
	DesiredState             DesiredState
	State                    DeploymentGroupState
	DependencyTimeoutSeconds int32
	StateChangedAt           time.Time
	CreatedAt                time.Time
	UpdatedAt                time.Time
	TerminatedAt             *time.Time
	// Components are in the order they were added.
	Components []DeploymentGroupComponent
}

// DeploymentGroupComponent is a component of a group. DeploymentID is chosen before the
// deployment is made, so it can name one that does not exist yet.
type DeploymentGroupComponent struct {
	Name         string
	Kind         DeploymentGroupComponentKind
	State        DeploymentGroupComponentState
	DeploymentID entity.DeploymentID
	DependsOn    []string
	CreatedAt    time.Time
}

// DeploymentGroupComponentInput is a component of a request: the input of the creation of its
// kind and the names of the components it depends on.
type DeploymentGroupComponentInput struct {
	Name      string
	Kind      DeploymentGroupComponentKind
	Create    CreateInput
	DependsOn []string
}

// CreateDeploymentGroupInput is the input of the creation of a group.
type CreateDeploymentGroupInput struct {
	ProjectID entity.ProjectID
	Name      string
	// DependencyTimeoutSeconds is DefaultDependencyTimeoutSeconds when nil.
	DependencyTimeoutSeconds *int32
	Components               []DeploymentGroupComponentInput
}

// AddDeploymentGroupComponentInput is the input of the add of a component.
type AddDeploymentGroupComponentInput struct {
	GroupID   deploymentgroup.DeploymentGroupID
	Component DeploymentGroupComponentInput
}

// RemoveDeploymentGroupComponentInput is the input of the removal of a component.
type RemoveDeploymentGroupComponentInput struct {
	GroupID deploymentgroup.DeploymentGroupID
	Name    string
}

// DeploymentGroupFilter is the filter of the group search.
type DeploymentGroupFilter struct {
	Name      *query.StringFilter
	State     *query.EnumFilter[DeploymentGroupState]
	CreatedAt *query.TimeFilter

	And []DeploymentGroupFilter
	Or  []DeploymentGroupFilter
	Not []DeploymentGroupFilter
}

// DeploymentGroupOrder is a field the group search sorts by.
type DeploymentGroupOrder int

// The order fields of the group search.
const (
	OrderDeploymentGroupCreatedAt DeploymentGroupOrder = iota
	OrderDeploymentGroupUpdatedAt
	OrderDeploymentGroupName
	OrderDeploymentGroupState
)

// DeploymentGroupSearchInput is the input of a group search.
type DeploymentGroupSearchInput = Search[DeploymentGroupFilter, DeploymentGroupOrder]

func invalidGroup(op errcode.Operation, msg string) error {
	return errcode.NewEntity(deploymentgroup.Kind{}.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// DeploymentGroupConflict is a request the state of the group refuses.
func DeploymentGroupConflict(op errcode.Operation, msg string) error {
	return errcode.NewEntity(deploymentgroup.Kind{}.Type(), op, errcode.Conflict).WithMsg(msg)
}

// DeploymentGroupNotFound is a group or a component that does not exist.
func DeploymentGroupNotFound(op errcode.Operation) error {
	return errcode.NewEntity(deploymentgroup.Kind{}.Type(), op, errcode.NotFound)
}

// Validate checks what is known without the database: the names, the order between the
// components and the input of each component. The ports of a component another depends on are
// checked once the preset and the model definition filled them.
func (in CreateDeploymentGroupInput) Validate() error {
	op := errcode.Create
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > MaxDeploymentGroupNameLength || strings.TrimSpace(in.Name) == "" {
		return invalidGroup(op, fmt.Sprintf("name is 1 to %d characters and not only spaces", MaxDeploymentGroupNameLength))
	}
	if t := in.DependencyTimeoutSeconds; t != nil && *t < 1 {
		return invalidGroup(op, "dependencyTimeoutSeconds is 1 or more")
	}
	if n := len(in.Components); n < 1 || n > MaxDeploymentGroupComponents {
		return invalidGroup(op, fmt.Sprintf("a group has 1 to %d components", MaxDeploymentGroupComponents))
	}
	edges := make(map[string][]string, len(in.Components))
	for i, c := range in.Components {
		if _, ok := edges[c.Name]; ok {
			return invalidGroup(op, fmt.Sprintf("the component name %q is used more than once", c.Name))
		}
		if err := c.validate(op, in.ProjectID, ComponentPath(i)); err != nil {
			return err
		}
		edges[c.Name] = c.DependsOn
	}
	for _, c := range in.Components {
		for _, d := range c.DependsOn {
			if _, ok := edges[d]; !ok {
				return invalidGroup(op, fmt.Sprintf("%q depends on %q, which is not a component", c.Name, d))
			}
		}
	}
	return checkAcyclic(op, edges)
}

// Validate checks the component of an add. Its dependencies are checked against the group.
func (in AddDeploymentGroupComponentInput) Validate() error {
	return in.Component.validate(errcode.Update, in.Component.Create.ProjectID, "")
}

// validate checks the component; path is the field path prefix of the refusals of its addresses.
func (c DeploymentGroupComponentInput) validate(op errcode.Operation, project entity.ProjectID, path string) error {
	if !validComponentName(c.Name) {
		return invalidGroup(op, fmt.Sprintf("a component name is 1 to %d lower case letters, digits and '-'", MaxDeploymentGroupComponentLength))
	}
	seen := make(map[string]bool, len(c.DependsOn))
	for _, d := range c.DependsOn {
		switch {
		case d == c.Name:
			return invalidGroup(op, fmt.Sprintf("%q depends on itself", c.Name))
		case seen[d]:
			return invalidGroup(op, fmt.Sprintf("%q names the dependency %q more than once", c.Name, d))
		}
		seen[d] = true
	}
	if c.Create.ProjectID != project {
		return invalidGroup(op, fmt.Sprintf("the project of the component %q is not the one of the group", c.Name))
	}
	if err := c.validateFrontends(op, path); err != nil {
		return err
	}
	var err error
	switch c.Kind {
	case ComponentDeployment:
		// The deployment API takes no model field, so neither does its component.
		if c.Create.Revision.NamesModel() {
			return invalidGroup(op, fmt.Sprintf("the component %q names a model: use the kind %s", c.Name, ComponentModelDeployment))
		}
		err = c.Create.Validate()
	case ComponentModelDeployment:
		err = c.Create.ValidateModel()
	default:
		return invalidGroup(op, fmt.Sprintf("%q is not a component kind", string(c.Kind)))
	}
	if err != nil {
		return err
	}
	if msg := environRefusal(c.Create.Revision.Environ); msg != "" {
		field := path + string(c.Kind) + ".initial_revision.environ"
		return errcode.NewEntity(deploymentgroup.Kind{}.Type(), op, errcode.InvalidInput).WithMsg(msg).
			Wrap(entityext.FieldErrors{{Path: field, Rule: "invalid", Msg: msg}})
	}
	return nil
}

// validateFrontends checks that the component says its addresses with ingressFrontends alone,
// each a port of the deployment and an ingress gateway group named once. A refusal names the
// field under path.
func (c DeploymentGroupComponentInput) validateFrontends(op errcode.Operation, path string) error {
	refuse := func(field, rule, msg string) error {
		return errcode.NewEntity(deploymentgroup.Kind{}.Type(), op, errcode.InvalidInput).WithMsg(msg).
			Wrap(entityext.FieldErrors{{Path: path + field, Rule: rule, Msg: msg}})
	}
	const taken = "the component %q takes ingressFrontends, not %s"
	switch {
	case c.Create.OpenToPublic != nil:
		return refuse("open_to_public", "unknown", fmt.Sprintf(taken, c.Name, "openToPublic"))
	case c.Create.RoutePort != nil:
		return refuse("route_port", "unknown", fmt.Sprintf(taken, c.Name, "routePort"))
	}
	type target struct {
		port  int
		group ingressgatewaygroupentity.IngressGatewayGroupID
	}
	seen := make(map[target]bool, len(c.Create.Frontends))
	for i, f := range c.Create.Frontends {
		item := FrontendPath(i)
		const noAddress = "an ingress frontend of the component %q takes no %s"
		switch {
		case f.Subdomain != nil:
			return refuse(item+".subdomain", "unknown", fmt.Sprintf(noAddress, c.Name, "name"))
		case f.Port != nil:
			return refuse(item+".port", "unknown", fmt.Sprintf(noAddress, c.Name, "port of the address"))
		case f.Enforcement != "":
			return refuse(item+".enforcement", "unknown", fmt.Sprintf(noAddress, c.Name, "enforcement"))
		}
		if msg := targetPortRange(f.TargetPort); msg != "" {
			return refuse(item+".target_port", "range", fmt.Sprintf("component %q: %s", c.Name, msg))
		}
		t := target{port: f.TargetPort, group: f.GroupID}
		if seen[t] {
			return refuse(item, "invalid", fmt.Sprintf("the component %q names a port and an ingress gateway group more than once", c.Name))
		}
		seen[t] = true
	}
	return nil
}

// validComponentName reports the names the database takes. They hold no '_', so no two
// names give the same environment variable.
func validComponentName(name string) bool {
	if len(name) < 1 || len(name) > MaxDeploymentGroupComponentLength {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
	})
}

// CheckComponentEnviron refuses an environment that sets a name a group gives: the one of the
// request, and the one the preset and the model definition filled.
func CheckComponentEnviron(op errcode.Operation, environ json.RawMessage) error {
	if msg := environRefusal(environ); msg != "" {
		return invalidGroup(op, msg)
	}
	return nil
}

// environRefusal is why CheckComponentEnviron refuses environ, empty when it takes it.
func environRefusal(environ json.RawMessage) string {
	if len(environ) == 0 {
		return ""
	}
	var env map[string]json.RawMessage
	if err := json.Unmarshal(environ, &env); err != nil {
		return "environ is a JSON object"
	}
	for k := range env {
		if strings.HasPrefix(k, ComponentEnvironPrefix) {
			return fmt.Sprintf("environ does not set a name that starts with %s", ComponentEnvironPrefix)
		}
	}
	return ""
}

// checkAcyclic refuses components that depend on each other in a cycle.
func checkAcyclic(op errcode.Operation, edges map[string][]string) error {
	const visiting, done = 1, 2
	state := make(map[string]int, len(edges))
	var walk func(name string) bool
	walk = func(name string) bool {
		if state[name] != 0 {
			return state[name] == done
		}
		state[name] = visiting
		for _, d := range edges[name] {
			if !walk(d) {
				return false
			}
		}
		state[name] = done
		return true
	}
	names := make([]string, 0, len(edges))
	for n := range edges {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		if !walk(n) {
			return invalidGroup(op, "the components depend on each other in a cycle")
		}
	}
	return nil
}

// CheckDependencyPorts refuses a dependency on a component with no port: no route to it can be
// opened.
func CheckDependencyPorts(op errcode.Operation, name string, ports []Port) error {
	if len(ports) == 0 {
		return invalidGroup(op, fmt.Sprintf("the component %q has no port, so no component can depend on it", name))
	}
	return nil
}

// CheckDependencyRevisions is CheckDependencyPorts for a component with a deployment: every
// active revision has a route, as the route rules read it, so one whose ports are not filled yet
// is taken.
func CheckDependencyRevisions(op errcode.Operation, name string, serving []RevisionPorts) error {
	if len(serving) == 0 || slices.ContainsFunc(serving, func(r RevisionPorts) bool { return !r.Routable() }) {
		return CheckDependencyPorts(op, name, nil)
	}
	return nil
}

// CheckComponentAddable refuses the add of a component to a group that is not ready.
func CheckComponentAddable(state DeploymentGroupState, desired DesiredState) error {
	switch {
	case desired == DesiredTerminated:
		return DeploymentGroupConflict(errcode.Update, "the termination of the group is requested")
	case state == DeploymentGroupCreating:
		return DeploymentGroupConflict(errcode.Update, "the group is still being created; add a component after it is ready")
	case state != DeploymentGroupReady:
		return DeploymentGroupConflict(errcode.Update, fmt.Sprintf("the group is %s", state))
	}
	return nil
}

// CheckComponentRemovable refuses the removal of a component of a group that failed or ends.
func CheckComponentRemovable(state DeploymentGroupState, desired DesiredState) error {
	switch {
	case desired == DesiredTerminated:
		return DeploymentGroupConflict(errcode.Update, "the termination of the group is requested")
	case state == DeploymentGroupCreating, state == DeploymentGroupReady:
		return nil
	}
	return DeploymentGroupConflict(errcode.Update, fmt.Sprintf("the group is %s", state))
}

// CheckPurgeableDeploymentGroup refuses the purge of a group that is not terminated.
func CheckPurgeableDeploymentGroup(state DeploymentGroupState) error {
	if state != DeploymentGroupTerminated {
		return DeploymentGroupConflict(errcode.Purge, "the group is not terminated")
	}
	return nil
}

// ValidateDeploymentGroupIDs checks the ids of a partial bulk request: 1 to MaxBulkItems, each
// once.
func ValidateDeploymentGroupIDs(op errcode.Operation, ids []deploymentgroup.DeploymentGroupID) error {
	if len(ids) == 0 || len(ids) > MaxBulkItems {
		return invalidGroup(op, fmt.Sprintf("1 to %d deployment groups are named", MaxBulkItems))
	}
	seen := make(map[deploymentgroup.DeploymentGroupID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return invalidGroup(op, fmt.Sprintf("deployment group %s is named twice", id))
		}
		seen[id] = true
	}
	return nil
}

// InvalidDeploymentGroup is a request on a group the input of which is not valid.
func InvalidDeploymentGroup(op errcode.Operation, msg string) error { return invalidGroup(op, msg) }
