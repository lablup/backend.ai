package recipe

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// Limits of the values. The entity packages do not import each other, so these repeat the
// limits of the create they name; internal/api/graphql/resolver tests that they stay equal.
const (
	maxClusterSize   = 100   // session.MaxClusterSize
	maxRoleLength    = 16    // session.MaxRoleLength
	maxEnvironKey    = 256   // session.MaxEnvironKeyLength
	maxSlotName      = 64    // session.MaxSlotNameLength, deployment.MaxSlotNameLength
	maxTagLength     = 64    // session.MaxTagLength
	maxTier          = 100   // session.MaxTier
	maxSessionScript = 65536 // session.MaxBootstrapScriptLength
	maxDeployScript  = 16384 // deployment.MaxBootstrapLength
	maxSlots         = 64    // deployment.MaxSlots
	maxMounts        = 64    // deployment.MaxMounts
	maxMountPath     = 1024  // deployment.MaxMountPathLength
	maxDefinition    = 128   // deployment.MaxDefinitionPath
	maxPresetValues  = 256   // deployment.MaxPresetValues
	maxPorts         = 32    // deployment.MaxPorts
	maxURLPath       = 1024  // deployment.MaxURLPathLength
	maxStrategyName  = 64    // deployment.MaxStrategyNameLen
	maxPort          = 65535
	minStatusCode    = 100
	maxStatusCode    = 599
	maxCanaryWeight  = 100
	// defaultMaxSurge is the max_surge of a rolling strategy that gives none, in percent.
	defaultMaxSurge = 0.5
)

// checker keeps the first failed check and rewrites the values in one form.
type checker struct {
	err error
	// path is the item of a revision the checks are on, written before the message.
	path string
	// op is the operation a failed check refuses; empty is a create.
	op errcode.Operation
}

func (c *checker) require(ok bool, msg string) {
	switch {
	case ok || c.err != nil:
	case c.op == "":
		c.err = invalid(c.path + msg)
	default:
		c.err = invalidAt(c.op, c.path+msg)
	}
}

func (c *checker) intIn(field string, v *int32, low, high int32) {
	if v != nil {
		c.require(*v >= low && *v <= high, fmt.Sprintf("%s is %d to %d", field, low, high))
	}
}

func (c *checker) atLeast(field string, v *int32, low int32) {
	if v != nil {
		c.require(*v >= low, fmt.Sprintf("%s is %d or more", field, low))
	}
}

func (c *checker) notNegative(field string, v *float64) {
	if v != nil {
		c.require(*v >= 0, field+" is 0 or more")
	}
}

func (c *checker) positive(field string, v *float64) {
	if v != nil {
		c.require(*v > 0, field+" is more than 0")
	}
}

func (c *checker) text(field string, v *string, limit int) {
	if v != nil {
		c.require(utf8.RuneCountInString(*v) <= limit, fmt.Sprintf("%s has at most %d characters", field, limit))
	}
}

func (c *checker) oneOf(field string, v *string, allowed ...string) {
	if v != nil {
		c.require(slices.Contains(allowed, *v), fmt.Sprintf("%s is one of %s", field, strings.Join(allowed, ", ")))
	}
}

func (c *checker) clusterMode(v *string) { c.oneOf("clusterMode", v, "SINGLE_NODE", "MULTI_NODE") }

func (c *checker) permission(field string, v *string) {
	c.oneOf(field, v, "READ_ONLY", "READ_WRITE")
}

func (c *checker) size(v *Size) {
	if v == nil {
		return
	}
	n, err := resourceopts.ParseSize(v.Expr)
	c.require(err == nil, "shmem is not a size")
	v.Expr = strconv.FormatInt(n, 10)
}

func (c *checker) slots(field string, slots []Slot) {
	for i, s := range slots {
		n := utf8.RuneCountInString(s.SlotName)
		c.require(n >= 1 && n <= maxSlotName, fmt.Sprintf("a slot name has 1 to %d characters", maxSlotName))
		c.require(!slices.ContainsFunc(slots[:i], func(o Slot) bool { return o.SlotName == s.SlotName }),
			fmt.Sprintf("%s names slot %q twice", field, s.SlotName))
		c.require(query.Decimal(s.Quantity).Valid() && !strings.HasPrefix(s.Quantity, "-"),
			"the quantity of "+s.SlotName+" is a decimal of 0 or more")
		slots[i].Quantity = shortDecimal(s.Quantity)
	}
	// The names differ and their order says nothing.
	slices.SortFunc(slots, func(a, b Slot) int { return strings.Compare(a.SlotName, b.SlotName) })
}

// shortDecimal drops the zeros that do not change a fixed-point number.
func shortDecimal(q string) string {
	whole, fraction, _ := strings.Cut(q, ".")
	whole, fraction = strings.TrimLeft(whole, "0"), strings.TrimRight(fraction, "0")
	if whole == "" {
		whole = "0"
	}
	if fraction == "" {
		return whole
	}
	return whole + "." + fraction
}

// object checks that a JSON value, when given, is an object, and writes it in one form. A
// null becomes a value left out.
func (c *checker) object(field string, v *jsontext.Value) {
	if len(*v) == 0 || v.Kind() == 'n' {
		*v = nil
		return
	}
	c.require(v.Kind() == '{', field+" is a JSON object")
	err := v.Canonicalize(jsontext.CanonicalizeRawInts(false))
	c.require(err == nil, field+" is not valid JSON")
}

func (c *checker) mounts(mounts []Mount) {
	var taken []string
	for _, m := range mounts {
		c.permission("mountPermission", m.MountPermission)
		if d := m.MountDestination; d != nil && *d != "" {
			c.require(!slices.Contains(taken, *d), "mount destination "+*d+" is given twice")
			taken = append(taken, *d)
		}
	}
}

func (c *checker) environKey(key string) {
	ok := len(key) <= maxEnvironKey && regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(key)
	c.require(ok, fmt.Sprintf("%q is not an environment variable name", key))
}

// reservedPort repeats the ports of the session create that the kernel runner uses.
func reservedPort(p int32) bool {
	switch p {
	case 2000, 2001, 2200, 7681:
		return true
	}
	return false
}

func (c *checker) group(g *GroupValues) {
	c.slots("resources", g.Resources)
	c.size(g.Shmem)
	c.shmemBelowMemory(g)
	for i, e := range g.Environ {
		c.environKey(e.Key)
		c.require(e.Value != nil, "environment variable "+e.Key+" has no value")
		c.require(!slices.ContainsFunc(g.Environ[:i], func(o Environ) bool { return o.Key == e.Key }),
			"environment variable "+e.Key+" is given twice")
	}
	slices.SortFunc(g.Environ, func(a, b Environ) int { return strings.Compare(a.Key, b.Key) })
	c.mounts(g.Mounts)
	c.text("bootstrapScript", g.BootstrapScript, maxSessionScript)
}

func (c *checker) preopenPorts(ports []int32) {
	for _, p := range ports {
		c.intIn("preopenPorts", &p, 1, maxPort)
		c.require(!reservedPort(p), fmt.Sprintf("preopenPorts: port %d is reserved", p))
	}
}

func (c *checker) shmemBelowMemory(g *GroupValues) {
	i := slices.IndexFunc(g.Resources, func(s Slot) bool { return s.SlotName == "mem" })
	if g.Shmem == nil || i < 0 {
		return
	}
	mem, ok := new(big.Rat).SetString(g.Resources[i].Quantity)
	shmem, sized := new(big.Rat).SetString(g.Shmem.Expr)
	c.require(!ok || !sized || shmem.Cmp(mem) < 0, "shmem is smaller than the memory")
}

// kernelGroups checks groups that replace the whole list: the role names each group.
func (c *checker) kernelGroups(groups []KernelGroup) {
	if groups == nil {
		return
	}
	var total int64
	main := 0
	for i := range groups {
		g := &groups[i]
		name := regexp.MustCompile(`^[a-z][a-z0-9_-]*$`).MatchString(g.Role) && len(g.Role) <= maxRoleLength
		c.require(name, fmt.Sprintf("role %q is not a name of 1 to %d lower case characters", g.Role, maxRoleLength))
		c.require(!slices.ContainsFunc(groups[:i], func(o KernelGroup) bool { return o.Role == g.Role }),
			fmt.Sprintf("role %q is given twice", g.Role))
		c.atLeast("replicaCount", g.ReplicaCount, 1)
		if g.ReplicaCount == nil {
			total++
		} else {
			total += int64(*g.ReplicaCount)
		}
		if g.Role == "main" {
			main++
		}
		c.group(&g.GroupValues)
		c.preopenPorts(g.PreopenPorts)
	}
	c.require(main == 1, "exactly one kernel group has the role main")
	c.require(total <= maxClusterSize, fmt.Sprintf("a session has at most %d kernels", maxClusterSize))
}

func (s *SessionSettings) normalize(c *checker) {
	c.oneOf("sessionType", s.SessionType, "INTERACTIVE", "BATCH")
	c.group(&s.GroupValues)
	// Merge puts the ports of the top level on every kernel group, though the create drops them.
	c.preopenPorts(s.PreopenPorts)
	c.intIn("clusterSize", s.ClusterSize, 1, maxClusterSize)
	c.kernelGroups(s.KernelGroups)
	c.require(s.KernelGroups == nil ||
		(s.ClusterSize == nil && len(s.Resources) == 0 && s.ImageID == nil && s.DeviceModelID == nil),
		"kernelGroups replaces clusterSize, imageId, resources and deviceModelId")
	c.clusterMode(s.ClusterMode)
	c.intIn("tier", s.Tier, 0, maxTier)
	c.oneOf("agentSelectionPolicy", s.AgentSelectionPolicy, "STRICT", "PREFERRED")
	if s.Interpolation != nil && s.Interpolation.Delimiters != nil {
		c.require(len(s.Interpolation.Delimiters) > 0, "interpolation needs at least one delimiter")
		for _, d := range s.Interpolation.Delimiters {
			c.require(d.Start != "" && d.End != "", "a delimiter has a start and an end")
		}
	}
	c.text("tag", s.Tag, maxTagLength)
	if s.Batch != nil {
		c.atLeast("batch.timeoutSec", s.Batch.TimeoutSec, 1)
		c.require(s.SessionType == nil || *s.SessionType == "BATCH", "the batch setting is for a batch session")
	}
	c.sessionFrontends(s.IngressFrontends)
}

// sessionFrontends checks the items alone; the apps and the use of the groups are checked when a
// session is created. With no name and no port, an app is named once.
func (c *checker) sessionFrontends(items []SessionIngressFrontend) {
	c.require(len(items) <= maxFrontends, fmt.Sprintf("ingressFrontends takes at most %d items", maxFrontends))
	for i, f := range items {
		n := utf8.RuneCountInString(f.AppName)
		c.require(n >= 1 && n <= maxAppName, fmt.Sprintf("appName of ingressFrontends has 1 to %d characters", maxAppName))
		c.require(f.IngressGatewayGroupID != nil, "an item of ingressFrontends has an ingressGatewayGroupId")
		c.require(!slices.ContainsFunc(items[:i], func(o SessionIngressFrontend) bool { return o.AppName == f.AppName }),
			"ingressFrontends names an app more than once")
	}
}

func (c *checker) deployment(d *DeploymentValues) {
	c.frontends(d.IngressFrontends)
	c.atLeast("replicaCount", d.ReplicaCount, 0)
	c.object("strategySettings", &d.StrategySettings)
	c.strategy(d.Strategy, d.StrategySettings)
	c.atLeast("revisionHistoryLimit", d.RevisionHistoryLimit, 1)
}

// maxFrontends is deployment.MaxFrontends.
const maxFrontends = 100

// maxAppName is the most characters of an app name, as SessionIngressFrontendInput takes.
const maxAppName = 256

// frontends checks the items alone; the ports of the revision and the use of the groups are
// checked by the start.
func (c *checker) frontends(items []IngressFrontend) {
	c.require(len(items) <= maxFrontends, fmt.Sprintf("ingressFrontends takes at most %d items", maxFrontends))
	for i, f := range items {
		c.require(f.IngressGatewayGroupID != nil, "an item of ingressFrontends has an ingressGatewayGroupId")
		c.intIn("targetPort", f.TargetPort, 1, maxPort)
		c.require(!slices.ContainsFunc(items[:i], func(o IngressFrontend) bool { return sameFrontend(f, o) }),
			"ingressFrontends names a port and an ingress gateway group more than once")
	}
}

// sameFrontend reports whether two items name one port and one live group.
func sameFrontend(a, b IngressFrontend) bool {
	if a.IngressGatewayGroupID == nil || b.IngressGatewayGroupID == nil {
		return false
	}
	x, live := a.IngressGatewayGroupID.ID()
	y, _ := b.IngressGatewayGroupID.ID()
	samePort := a.TargetPort == b.TargetPort || (a.TargetPort != nil && b.TargetPort != nil && *a.TargetPort == *b.TargetPort)
	return live && x == y && samePort
}

func (c *checker) revision(r *RevisionValues) {
	c.clusterMode(r.ClusterMode)
	c.atLeast("clusterSize", r.ClusterSize, 1)
	c.require(len(r.ResourceSlots) <= maxSlots, fmt.Sprintf("resourceSlots takes at most %d slots", maxSlots))
	c.slots("resourceSlots", r.ResourceSlots)
	c.resourceOpts(&r.ResourceOpts)
	c.textObject("environ", &r.Environ)
	why := resourceopts.EnvironRefusal(r.Environ)
	c.require(why == "", why)
	c.require(len(r.Mounts) <= maxMounts, fmt.Sprintf("mounts takes at most %d folders", maxMounts))
	for _, m := range r.Mounts {
		c.text("subpath", m.Subpath, maxMountPath)
		c.text("mountDestination", m.MountDestination, maxMountPath)
	}
	c.mounts(r.Mounts)
}

// textObject is an object whose values are all text.
func (c *checker) textObject(field string, v *jsontext.Value) {
	c.object(field, v)
	if *v == nil {
		return
	}
	var values map[string]jsontext.Value
	c.require(json.Unmarshal(*v, &values) == nil, field+" is a JSON object")
	for key, value := range values {
		c.require(value.Kind() == '"', fmt.Sprintf("%s: the value of %q is text", field, key))
	}
}

// resourceOpts writes shmem as the text of a number of bytes.
func (c *checker) resourceOpts(v *jsontext.Value) {
	c.textObject("resourceOpts", v)
	if *v == nil {
		return
	}
	shmem, err := resourceopts.Shmem(*v)
	if err != nil {
		c.require(false, err.Error())
		return
	}
	if shmem != nil {
		*v = jsontext.Value(`{"shmem":"` + strconv.FormatInt(*shmem, 10) + `"}`)
	}
}

func (c *checker) healthCheck(h *HealthCheck) {
	if h == nil {
		return
	}
	c.intIn("healthCheck.port", h.Port, 1, maxPort)
	if h.Path != nil {
		c.require(*h.Path != "", "healthCheck.path is empty")
		c.text("healthCheck.path", h.Path, maxURLPath)
	}
	c.positive("healthCheck.interval", h.Interval)
	c.atLeast("healthCheck.maxRetries", h.MaxRetries, 1)
	c.notNegative("healthCheck.initialDelay", h.InitialDelay)
	c.positive("healthCheck.maxWaitTime", h.MaxWaitTime)
	c.intIn("healthCheck.expectedStatusCode", h.ExpectedStatusCode, minStatusCode+1, maxStatusCode)
}

func (c *checker) metricsEndpoint(m *MetricsEndpoint) {
	if m == nil {
		return
	}
	// A value left out is checked as one in range.
	e := metricsendpoint.Endpoint{Port: 1, Path: "/"}
	if m.Port != nil {
		e.Port = *m.Port
	}
	if m.Path != nil {
		e.Path = *m.Path
	}
	if err := e.Check(); err != nil {
		c.require(false, err.Error())
	}
}

// portsNamed checks that the health check and the metrics endpoint name one of the ports,
// when the ports are given.
func (c *checker) portsNamed(r *DeploymentRevision) {
	named := func(field string, port *int32) {
		if r.Ports != nil && port != nil {
			has := slices.ContainsFunc(r.Ports, func(p Port) bool { return p.Port == *port })
			c.require(has, "the port of "+field+" is not in ports")
		}
	}
	if r.HealthCheck != nil {
		named("healthCheck", r.HealthCheck.Port)
	}
	if r.MetricsEndpoint != nil {
		named("metricsEndpoint", r.MetricsEndpoint.Port)
	}
}

func (s *DeploymentSettings) normalize(c *checker) {
	c.deployment(&s.DeploymentValues)
	r := s.InitialRevision
	if r == nil {
		return
	}
	c.revision(&r.RevisionValues)
	c.require(len(r.Ports) <= maxPorts, fmt.Sprintf("ports takes at most %d ports", maxPorts))
	for i, p := range r.Ports {
		c.intIn("ports.port", &p.Port, 1, maxPort)
		c.oneOf("ports.protocol", &p.Protocol, "TCP", "HTTP", "PREOPEN", "VNC", "RDP")
		c.require(!slices.ContainsFunc(r.Ports[:i], func(o Port) bool { return o.Port == p.Port }),
			fmt.Sprintf("port %d is given twice", p.Port))
	}
	c.healthCheck(r.HealthCheck)
	c.metricsEndpoint(r.MetricsEndpoint)
	c.portsNamed(r)
	c.text("bootstrapScript", r.BootstrapScript, maxDeployScript)
	c.notNegative("terminationGracePeriod", r.TerminationGracePeriod)
}

func (s *ModelDeploymentSettings) normalize(c *checker) {
	c.deployment(&s.DeploymentValues)
	r := s.InitialRevision
	if r == nil {
		return
	}
	c.revision(&r.RevisionValues)
	c.require(len(r.PresetValues) <= maxPresetValues,
		fmt.Sprintf("presetValues takes at most %d values", maxPresetValues))
	for i, v := range r.PresetValues {
		if v.RuntimeVariantPresetID == nil {
			continue
		}
		c.require(!slices.ContainsFunc(r.PresetValues[:i], func(o PresetValue) bool {
			return o.RuntimeVariantPresetID != nil && *o.RuntimeVariantPresetID == *v.RuntimeVariantPresetID
		}), "presetValues names a runtime variant preset twice")
	}
	if m := r.ModelMountConfig; m != nil {
		c.permission("modelMountConfig.permission", m.Permission)
		c.text("modelMountConfig.subpath", m.Subpath, maxMountPath)
		c.text("modelMountConfig.mountDestination", m.MountDestination, maxMountPath)
		if d := m.MountDestination; d != nil && *d != "" {
			c.require(strings.HasPrefix(*d, "/"), "modelMountConfig.mountDestination is an absolute path")
		}
		c.text("modelMountConfig.definitionPath", m.DefinitionPath, maxDefinition)
	}
	c.object("modelDefinition", &r.ModelDefinition)
}
