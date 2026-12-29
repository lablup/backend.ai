package deployment

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// PortlessRevision is a model revision with no port and the model definitions the database
// holds for it: the one stored on the revision, the override of the request and the default of
// its runtime variant. ReadsFiles reports a runtime variant that reads the definition of the
// model folder.
type PortlessRevision struct {
	ID         RevisionID
	Stored     json.RawMessage
	Override   json.RawMessage
	Default    json.RawMessage
	ReadsFiles bool
	// Folder is where the model definition file is.
	Folder ModelFolder
	// ServedName, DeploymentName, VariantName, Metrics, Bootstrap, Environ, Destination and
	// Values are what ServeModel takes beside the definitions (ModelSources).
	ServedName, DeploymentName, VariantName string
	Metrics                                 *MetricsEndpoint
	Bootstrap                               *string
	Environ                                 json.RawMessage
	Destination                             string
	Values                                  []PresetValue
}

// Serve returns what the revision serves from the layers of its definitions, so that it runs as
// main ran it: ServeModel, which runs the first model, without the stored startup command, which main did not run for a model
// deployment, and BACKEND_MODEL_PATH set to the model path of the last model over any other value. A revision
// ServeModel refuses is served with its ports and health check alone, and Refused says why.
// There is no port for layers that name none.
func (r PortlessRevision) Serve(layers []DefinitionLayer) (Serving, error) {
	merged, err := definedModels(layers)
	if err != nil {
		return Serving{}, err
	}
	out, err := servingOfModels(merged, true)
	if err != nil || len(out.Ports) == 0 {
		return out, err
	}
	definitions := make([]json.RawMessage, len(layers))
	for i, l := range layers {
		definitions[i] = l.Raw
	}
	model, err := ServeModel(errcode.Update, ModelSources{
		ServedName: r.ServedName, DeploymentName: r.DeploymentName, VariantName: r.VariantName, Definitions: definitions,
		Metrics: r.Metrics, Bootstrap: r.Bootstrap, Values: r.Values, Environ: r.Environ, Destination: &r.Destination, Migrated: true,
	})
	if err != nil {
		out.Refused = err
		return out, nil
	}
	// main started every model in one kernel, whose BACKEND_MODEL_PATH was the path of the last.
	path := model.Destination
	if last := merged[len(merged)-1].ModelPath; last != nil {
		path = *last
	}
	if model.Environ, err = withVariable(model.Environ, modelPathVariable, path); err != nil {
		return Serving{}, err
	}
	served := Serving{Ports: model.Ports, Model: &model}
	if model.HealthCheck != nil {
		check := model.HealthCheck.Resolve()
		served.HealthCheck = &check
	}
	return served, nil
}

// NeedsFile reports a revision whose definition can be in the model folder only: a runtime
// variant that reads it and no stored definition, which would hold what the file said.
func (r PortlessRevision) NeedsFile() bool { return r.ReadsFiles && !hasDefinition(r.Stored) }

// LayersWithFile returns the definitions of a revision that NeedsFile with the definition of the
// file, from the lowest priority to the highest. A nil file adds no value.
func (r PortlessRevision) LayersWithFile(file json.RawMessage) []DefinitionLayer {
	return []DefinitionLayer{{Raw: r.Default}, {Raw: file}, {Raw: r.Override}}
}

// Layers returns the definitions of the database from the lowest priority to the highest. A
// stored definition is resolved, so the default of the runtime variant is not under it, not even
// for a value it stores as null. ok is false for a revision that NeedsFile.
func (r PortlessRevision) Layers() (layers []DefinitionLayer, ok bool) {
	if r.NeedsFile() {
		return nil, false
	}
	if hasDefinition(r.Stored) {
		return []DefinitionLayer{{Raw: r.Stored, Resolved: true}, {Raw: r.Override}}, true
	}
	return []DefinitionLayer{{Raw: r.Default}, {Raw: r.Override}}, true
}

// DefinitionLayer is one model definition of the sources of a revision. Resolved marks a
// definition stored in its complete form, where a health check that names no `enable` is off.
type DefinitionLayer struct {
	Raw      json.RawMessage
	Resolved bool
}

// withVariable returns the environment with the variable set to value.
func withVariable(environ json.RawMessage, name, value string) (json.RawMessage, error) {
	env := map[string]json.RawMessage{}
	if err := json.Unmarshal(environ, &env); err != nil {
		return nil, fmt.Errorf("read the environment: %w", err)
	}
	b, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	env[name] = b
	return json.Marshal(env)
}

// Serving is what a model definition says a replica serves. HealthCheck is nil for none.
type Serving struct {
	Ports       []Port
	HealthCheck *HealthCheck
	// Model holds the command, the bootstrap script, the environment and the metrics endpoint;
	// nil for none.
	Model *ModelServing
	// Refused is why Model is nil for a revision PortlessRevision.Serve was asked for.
	Refused error
}

// ServingOf merges the layers, from the lowest priority to the highest, as the model
// definitions of the manager are merged: the models by their position, and each value a layer
// gives over the one below, null not counting. The ports are the service ports of the models
// and the health check is the one of the first model, when it is enabled. A health check that
// does not meet the rules is left out; the ports stay.
func ServingOf(layers ...DefinitionLayer) (Serving, error) {
	merged, err := definedModels(layers)
	if err != nil {
		return Serving{}, err
	}
	return servingOfModels(merged, false)
}

// definedModels merges the models of the layers by their position.
func definedModels(layers []DefinitionLayer) ([]definedModel, error) {
	var merged []definedModel
	for _, l := range layers {
		models, err := parseDefinition(l)
		if err != nil {
			return nil, err
		}
		for i, m := range models {
			if i == len(merged) {
				merged = append(merged, m)
				continue
			}
			merged[i] = merged[i].under(m)
		}
	}
	return merged, nil
}

// servingOfModels is ServingOf of merged models. migrated is as ModelSources.Migrated.
func servingOfModels(merged []definedModel, migrated bool) (Serving, error) {
	var out Serving
	for _, m := range merged {
		p := m.Service.Port
		if p == nil {
			continue
		}
		if *p < 1 || *p > maxPortNumber {
			return Serving{}, fmt.Errorf("a port is 1 to %d: %d", maxPortNumber, *p)
		}
		if !slices.ContainsFunc(out.Ports, func(x Port) bool { return x.Port == *p }) {
			out.Ports = append(out.Ports, Port{Port: *p, Protocol: PortPreopen})
		}
	}
	if len(out.Ports) > MaxPorts {
		return Serving{}, fmt.Errorf("the definition has more than %d ports", MaxPorts)
	}
	if len(merged) == 0 || merged[0].Service.Port == nil {
		return out, nil
	}
	h := merged[0].Service.HealthCheck
	if merged[0].badCheck || h.Enable == nil || !*h.Enable {
		return out, nil
	}
	if migrated {
		h.MaxRetries = oneForNoRetries(h.MaxRetries)
	}
	check := HealthCheckInput{
		Port: *merged[0].Service.Port, Path: h.Path, Interval: h.Interval, MaxRetries: h.MaxRetries,
		InitialDelay: h.InitialDelay, MaxWaitTime: h.MaxWaitTime, ExpectedStatusCode: h.ExpectedStatusCode,
	}
	if check.check(errcode.Update) != nil {
		return out, nil
	}
	resolved := check.Resolve()
	out.HealthCheck = &resolved
	return out, nil
}

// definedModel holds the values of one model of a definition that a replica serves with. A nil
// value is not given.
type definedModel struct {
	ModelPath *string
	Service   struct {
		Port        *int32
		HealthCheck definedHealthCheck
	}
	// badCheck is set for a health check whose values cannot be read.
	badCheck bool
}

type definedHealthCheck struct {
	Enable             *bool    `json:"enable"`
	Path               *string  `json:"path"`
	Interval           *float64 `json:"interval"`
	MaxRetries         *int32   `json:"max_retries"`
	InitialDelay       *float64 `json:"initial_delay"`
	MaxWaitTime        *float64 `json:"max_wait_time"`
	ExpectedStatusCode *int32   `json:"expected_status_code"`
}

// under returns the values of over on m.
func (m definedModel) under(over definedModel) definedModel {
	m.badCheck = m.badCheck || over.badCheck
	m.ModelPath = pick(m.ModelPath, over.ModelPath)
	s, o := &m.Service, over.Service
	s.Port = pick(s.Port, o.Port)
	h, oh := &s.HealthCheck, o.HealthCheck
	h.Enable, h.Path, h.Interval = pick(h.Enable, oh.Enable), pick(h.Path, oh.Path), pick(h.Interval, oh.Interval)
	h.MaxRetries, h.InitialDelay = pick(h.MaxRetries, oh.MaxRetries), pick(h.InitialDelay, oh.InitialDelay)
	h.MaxWaitTime, h.ExpectedStatusCode = pick(h.MaxWaitTime, oh.MaxWaitTime), pick(h.ExpectedStatusCode, oh.ExpectedStatusCode)
	return m
}

// oneForNoRetries reads max_retries 0, which main took as one failure, as 1.
func oneForNoRetries(n *int32) *int32 {
	if n != nil && *n == 0 {
		one := int32(1)
		return &one
	}
	return n
}

func pick[T any](base, over *T) *T {
	if over != nil {
		return over
	}
	return base
}

func hasDefinition(raw []byte) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && string(t) != "null"
}

// parseDefinition reads the models of a layer. A key is read in its snake case and its kebab
// case form.
func parseDefinition(l DefinitionLayer) ([]definedModel, error) {
	if !hasDefinition(l.Raw) {
		return nil, nil
	}
	var tree struct {
		Models []map[string]json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(l.Raw, &tree); err != nil {
		return nil, fmt.Errorf("read the model definition: %w", err)
	}
	out := make([]definedModel, len(tree.Models))
	for i, m := range tree.Models {
		service, err := snakeKeys(m["service"])
		if err != nil {
			return nil, err
		}
		if raw := service["port"]; hasDefinition(raw) {
			if err := json.Unmarshal(raw, &out[i].Service.Port); err != nil {
				return nil, fmt.Errorf("read the port: %w", err)
			}
		}
		if raw := snakeCase(m)["model_path"]; hasDefinition(raw) {
			if err := json.Unmarshal(raw, &out[i].ModelPath); err != nil {
				return nil, fmt.Errorf("read the model path: %w", err)
			}
		}
		check, ok := parseHealthCheck(service["health_check"], l.Resolved)
		out[i].Service.HealthCheck, out[i].badCheck = check, !ok
	}
	return out, nil
}

// parseHealthCheck reads the health check of a service; ok is false for one that cannot be
// read. In a resolved layer a health check that names no `enable` is off.
func parseHealthCheck(raw json.RawMessage, resolved bool) (check definedHealthCheck, ok bool) {
	if !hasDefinition(raw) {
		return definedHealthCheck{}, true
	}
	obj, err := snakeKeys(raw)
	if err != nil {
		return definedHealthCheck{}, false
	}
	if _, named := obj["enable"]; !named && resolved {
		obj["enable"] = json.RawMessage("false")
	}
	b, err := json.Marshal(obj)
	if err != nil || json.Unmarshal(b, &check) != nil {
		return definedHealthCheck{}, false
	}
	return check, true
}

// snakeKeys reads a JSON object with `-` of each key as `_`; nil for none.
func snakeKeys(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if !hasDefinition(raw) {
		return nil, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("read the model definition: %w", err)
	}
	return snakeCase(obj), nil
}
