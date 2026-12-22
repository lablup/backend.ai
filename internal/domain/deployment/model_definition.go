package deployment

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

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
}

// Layers returns the definitions of the database from the lowest priority to the highest. ok is
// false for a revision whose definition can be in the model folder only: a runtime variant that
// reads it and no stored definition, which would hold what the file said.
func (r PortlessRevision) Layers() (layers []DefinitionLayer, ok bool) {
	if r.ReadsFiles && !hasDefinition(r.Stored) {
		return nil, false
	}
	return []DefinitionLayer{{Raw: r.Default}, {Raw: r.Stored, Resolved: true}, {Raw: r.Override}}, true
}

// DefinitionLayer is one model definition of the sources of a revision. Resolved marks a
// definition stored in its complete form, where a health check that names no `enable` is off.
type DefinitionLayer struct {
	Raw      json.RawMessage
	Resolved bool
}

// Serving is what a model definition says a replica serves. HealthCheck is nil for none.
type Serving struct {
	Ports       []Port
	HealthCheck *HealthCheck
}

// ServingOf merges the layers, from the lowest priority to the highest, as the model
// definitions of the manager are merged: the models by their position, and each value a layer
// gives over the one below, null not counting. The ports are the service ports of the models
// and the health check is the one of the first model, when it is enabled.
func ServingOf(layers ...DefinitionLayer) (Serving, error) {
	var merged []definedModel
	for _, l := range layers {
		models, err := parseDefinition(l)
		if err != nil {
			return Serving{}, err
		}
		for i, m := range models {
			if i == len(merged) {
				merged = append(merged, m)
				continue
			}
			merged[i] = merged[i].under(m)
		}
	}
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
	if h.Enable == nil || !*h.Enable {
		return out, nil
	}
	check := HealthCheckInput{
		Port: *merged[0].Service.Port, Path: h.Path, Interval: h.Interval, MaxRetries: h.MaxRetries,
		InitialDelay: h.InitialDelay, MaxWaitTime: h.MaxWaitTime, ExpectedStatusCode: h.ExpectedStatusCode,
	}
	if err := check.check(errcode.Update); err != nil {
		return Serving{}, err
	}
	resolved := check.Resolve()
	out.HealthCheck = &resolved
	return out, nil
}

// definedModel holds the values of one model of a definition that a replica serves with. A nil
// value is not given.
type definedModel struct {
	Service struct {
		Port        *int32 `json:"port"`
		HealthCheck struct {
			Enable             *bool    `json:"enable"`
			Path               *string  `json:"path"`
			Interval           *float64 `json:"interval"`
			MaxRetries         *int32   `json:"max_retries"`
			InitialDelay       *float64 `json:"initial_delay"`
			MaxWaitTime        *float64 `json:"max_wait_time"`
			ExpectedStatusCode *int32   `json:"expected_status_code"`
		} `json:"health_check"`
	} `json:"service"`
}

// under returns the values of over on m.
func (m definedModel) under(over definedModel) definedModel {
	s, o := &m.Service, over.Service
	s.Port = pick(s.Port, o.Port)
	h, oh := &s.HealthCheck, o.HealthCheck
	h.Enable, h.Path, h.Interval = pick(h.Enable, oh.Enable), pick(h.Path, oh.Path), pick(h.Interval, oh.Interval)
	h.MaxRetries, h.InitialDelay = pick(h.MaxRetries, oh.MaxRetries), pick(h.InitialDelay, oh.InitialDelay)
	h.MaxWaitTime, h.ExpectedStatusCode = pick(h.MaxWaitTime, oh.MaxWaitTime), pick(h.ExpectedStatusCode, oh.ExpectedStatusCode)
	return m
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
		if !hasDefinition(service["health_check"]) {
			delete(service, "health_check")
		}
		health, err := snakeKeys(service["health_check"])
		if err != nil {
			return nil, err
		}
		if health != nil {
			if _, ok := health["enable"]; !ok && l.Resolved {
				health["enable"] = json.RawMessage("false")
			}
			if service["health_check"], err = json.Marshal(health); err != nil {
				return nil, fmt.Errorf("read the health check: %w", err)
			}
		}
		raw, err := json.Marshal(struct {
			Service map[string]json.RawMessage `json:"service"`
		}{service})
		if err != nil {
			return nil, fmt.Errorf("read the service: %w", err)
		}
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			return nil, fmt.Errorf("read the service: %w", err)
		}
	}
	return out, nil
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
	out := make(map[string]json.RawMessage, len(obj))
	for k, v := range obj {
		out[strings.ReplaceAll(k, "-", "_")] = v
	}
	return out, nil
}
