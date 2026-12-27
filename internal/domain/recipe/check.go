package recipe

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// Limits of the values. The entity packages do not import each other, so each repeats the
// limit of the create input it names.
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
	maxStrategyBytes = 8192  // deploymentrevisionpreset.MaxStrategySettingsBytes
	maxPort          = 65535
	minStatusCode    = 100
	maxStatusCode    = 599
)

// checker keeps the first failed check and rewrites the values in one form.
type checker struct{ err error }

func (c *checker) require(ok bool, msg string) {
	if !ok && c.err == nil {
		c.err = invalid(msg)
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
	c.oneOf(field, v, "NONE", "READ_ONLY", "READ_WRITE")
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
	c.require(len(slots) <= maxSlots, fmt.Sprintf("%s takes at most %d slots", field, maxSlots))
	for i, s := range slots {
		n := utf8.RuneCountInString(s.SlotName)
		c.require(n >= 1 && n <= maxSlotName, fmt.Sprintf("a slot name has 1 to %d characters", maxSlotName))
		c.require(!slices.ContainsFunc(slots[:i], func(o Slot) bool { return o.SlotName == s.SlotName }),
			fmt.Sprintf("%s names slot %q twice", field, s.SlotName))
		c.require(query.Decimal(s.Quantity).Valid() && !strings.HasPrefix(s.Quantity, "-"),
			"the quantity of "+s.SlotName+" is a decimal of 0 or more")
		slots[i].Quantity = shortDecimal(s.Quantity)
	}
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
	c.require(len(mounts) <= maxMounts, fmt.Sprintf("mounts takes at most %d folders", maxMounts))
	var taken []string
	for _, m := range mounts {
		c.permission("mountPermission", m.MountPermission)
		c.text("subpath", m.Subpath, maxMountPath)
		c.text("mountDestination", m.MountDestination, maxMountPath)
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

func (c *checker) group(g *GroupValues) {
	c.slots("resources", g.Resources)
	c.size(g.Shmem)
	for i, e := range g.Environ {
		c.environKey(e.Key)
		c.require(!slices.ContainsFunc(g.Environ[:i], func(o Environ) bool { return o.Key == e.Key }),
			"environment variable "+e.Key+" is given twice")
	}
	c.mounts(g.Mounts)
	for _, p := range g.PreopenPorts {
		c.intIn("preopenPorts", &p, 1, maxPort)
	}
	c.text("bootstrapScript", g.BootstrapScript, maxSessionScript)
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
	}
	c.require(main == 1, "exactly one kernel group has the role main")
	c.require(total <= maxClusterSize, fmt.Sprintf("a session has at most %d kernels", maxClusterSize))
}

func (s *SessionSettings) normalize(c *checker) {
	c.oneOf("sessionType", s.SessionType, "INTERACTIVE", "BATCH")
	c.group(&s.GroupValues)
	c.intIn("clusterSize", s.ClusterSize, 1, maxClusterSize)
	c.kernelGroups(s.KernelGroups)
	c.require(s.KernelGroups == nil || (s.ClusterSize == nil && s.Resources == nil && s.ImageID == nil),
		"kernelGroups replaces clusterSize, imageId and resources")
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
}

func (c *checker) deployment(d *DeploymentValues) {
	c.intIn("routePort", d.RoutePort, 1, maxPort)
	c.atLeast("replicaCount", d.ReplicaCount, 0)
	if d.Strategy != nil {
		c.require(*d.Strategy != "", "strategy is empty")
		c.text("strategy", d.Strategy, maxStrategyName)
	}
	c.object("strategySettings", &d.StrategySettings)
	c.require(len(d.StrategySettings) <= maxStrategyBytes,
		fmt.Sprintf("strategySettings has at most %d bytes", maxStrategyBytes))
	c.atLeast("revisionHistoryLimit", d.RevisionHistoryLimit, 1)
}

func (c *checker) revision(r *RevisionValues) {
	c.clusterMode(r.ClusterMode)
	c.atLeast("clusterSize", r.ClusterSize, 1)
	c.slots("resourceSlots", r.ResourceSlots)
	c.resourceOpts(&r.ResourceOpts)
	c.object("environ", &r.Environ)
	if r.Environ != nil {
		var env map[string]string
		c.require(json.Unmarshal(r.Environ, &env) == nil, "environ is a JSON object of text values")
		for key := range env {
			c.environKey(key)
		}
	}
	c.mounts(r.Mounts)
}

// resourceOpts writes shmem as a number of bytes.
func (c *checker) resourceOpts(v *jsontext.Value) {
	c.object("resourceOpts", v)
	if *v == nil {
		return
	}
	shmem, err := resourceopts.Shmem(*v)
	if err != nil {
		c.require(false, err.Error())
		return
	}
	if shmem != nil {
		*v = jsontext.Value(`{"shmem":` + strconv.FormatInt(*shmem, 10) + `}`)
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
	if h := r.HealthCheck; h != nil {
		c.intIn("healthCheck.port", h.Port, 1, maxPort)
		c.text("healthCheck.path", h.Path, maxURLPath)
		c.notNegative("healthCheck.interval", h.Interval)
		c.atLeast("healthCheck.maxRetries", h.MaxRetries, 0)
		c.notNegative("healthCheck.initialDelay", h.InitialDelay)
		c.notNegative("healthCheck.maxWaitTime", h.MaxWaitTime)
		c.intIn("healthCheck.expectedStatusCode", h.ExpectedStatusCode, minStatusCode, maxStatusCode)
	}
	if m := r.MetricsEndpoint; m != nil {
		c.intIn("metricsEndpoint.port", m.Port, 1, maxPort)
		c.text("metricsEndpoint.path", m.Path, maxURLPath)
	}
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
		c.text("modelMountConfig.definitionPath", m.DefinitionPath, maxDefinition)
	}
	c.object("modelDefinition", &r.ModelDefinition)
}
