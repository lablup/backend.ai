package recipe

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// inputRule is what a recipe does not take of one create input.
type inputRule struct {
	// rejected maps a field to the reason.
	rejected map[string]string
	// children maps a field to its input, for the inputs that have a rule.
	children map[string]string
}

// inputRules returns the rules by the name of the GraphQL input.
func inputRules() map[string]inputRule {
	const (
		perRun   = "it differs from run to run"
		outward  = "it opens the workload to the outside"
		template = "a recipe does not refer to another template"
		folder   = "a folder is named only as the default of a recipe input"
		old      = "a deployment takes no model; write a model deployment recipe"
		device   = "the device condition of an execution configuration chooses the device model"
		many     = "a recipe is used many times"
	)
	deployment := map[string]string{
		"projectId": perRun, "resourceGroupId": perRun, "name": perRun, "agentIds": perRun,
		"recipe": "a recipe does not start from a recipe",
	}
	mountByID := inputRule{rejected: map[string]string{"vfolderId": folder}}
	return map[string]inputRule{
		"CreateSessionInput": {
			rejected: map[string]string{
				"projectId": perRun, "userId": perRun, "name": perRun, "resourceGroupId": perRun,
				"agentIds": perRun, "dependencies": perRun, "networkId": perRun, "sessionGroupId": perRun,
				"callbackUrl": outward, "sessionTemplateId": template, "deviceModelId": device, "recipe": "a recipe does not start from a recipe",
				"runsImageCommand": "only a request chooses it",
			},
			children: map[string]string{
				"kernelGroups": "CreateSessionKernelGroupInput", "mounts": "KernelGroupVFolderMountInput",
				"batch": "SessionBatchInput", "ingressFrontends": "SessionIngressFrontendInput",
			},
		},
		"CreateSessionKernelGroupInput": {
			rejected: map[string]string{"deviceModelId": device},
			children: map[string]string{"mounts": "KernelGroupVFolderMountInput"},
		},
		"SessionIngressFrontendInput": {
			rejected: map[string]string{"subdomain": many, "port": many, "portEnforcement": many},
		},
		"KernelGroupVFolderMountInput": mountByID,
		"SessionBatchInput":            {rejected: map[string]string{"startsAt": perRun}},
		"CreateDeploymentInput": {
			rejected: deployment,
			children: map[string]string{
				"initialRevision": "InitialDeploymentRevisionInput", "ingressFrontends": "DeploymentIngressFrontendInput",
			},
		},
		"DeploymentIngressFrontendInput": {
			rejected: map[string]string{"subdomain": many, "port": many, "portEnforcement": many},
		},
		"InitialDeploymentRevisionInput": {
			rejected: map[string]string{
				"revisionPresetId": old, "runtimeVariantId": old, "presetValues": old,
				"modelMountConfig": old, "modelDefinition": old, "callbackUrl": outward, "deviceModelId": device,
			},
			children: map[string]string{"mounts": "DeploymentRevisionMountInput"},
		},
		"CreateModelDeploymentInput": {
			rejected: deployment,
			children: map[string]string{
				"initialRevision": "InitialModelRevisionInput", "ingressFrontends": "DeploymentIngressFrontendInput",
			},
		},
		"InitialModelRevisionInput": {
			rejected: map[string]string{"revisionPresetId": template, "deviceModelId": device},
			children: map[string]string{
				"mounts": "DeploymentRevisionMountInput", "modelMountConfig": "ModelMountConfigInput",
			},
		},
		"DeploymentRevisionMountInput": mountByID,
		"ModelMountConfigInput":        mountByID,
	}
}

// rejection walks one JSON value of an input and returns the first field a recipe does not take.
type rejection struct {
	rules map[string]inputRule
	// op is the operation the refusal is of.
	op errcode.Operation
}

func (r rejection) check(raw jsontext.Value, input, path string) error {
	if raw.Kind() == '[' {
		var items []jsontext.Value
		if err := json.Unmarshal(raw, &items); err != nil {
			return invalidAt(r.op, err.Error())
		}
		for i, item := range items {
			if err := r.check(item, input, fmt.Sprintf("%s%d.", path, i)); err != nil {
				return err
			}
		}
		return nil
	}
	if raw.Kind() != '{' {
		return nil
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return invalidAt(r.op, err.Error())
	}
	rule := r.rules[input]
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if reason, ok := rule.rejected[name]; ok {
			return invalidAt(r.op, fmt.Sprintf("%s%s cannot be written: %s", path, name, reason))
		}
		if child, ok := rule.children[name]; ok {
			if err := r.check(fields[name], child, path+name+"."); err != nil {
				return err
			}
		}
	}
	return nil
}

// Parse is ParseAt of settings that are not part of a revision.
func Parse(kind Kind, raw []byte) (Settings, error) { return ParseAt(kind, "", raw) }

// ParseAt reads the settings of a recipe of kind. path is the item of the revision, which the
// error names before the field. It rejects a field the create input of the
// kind does not have and a field a recipe cannot hold, and checks the values given. A null is
// a field left out.
func ParseAt(kind Kind, path string, raw []byte) (Settings, error) {
	return parseAt(errcode.Create, kind, path, raw)
}

// parseAt is ParseAt whose refusals are of the operation op.
func parseAt(op errcode.Operation, kind Kind, path string, raw []byte) (Settings, error) {
	var (
		s     Settings
		input string
	)
	switch kind {
	case KindSession:
		s, input = &SessionSettings{}, "CreateSessionInput"
	case KindDeployment:
		s, input = &DeploymentSettings{}, "CreateDeploymentInput"
	case KindModelDeployment:
		s, input = &ModelDeploymentSettings{}, "CreateModelDeploymentInput"
	default:
		return nil, invalidAt(op, fmt.Sprintf("%q is not a recipe kind", string(kind)))
	}
	if t := bytes.TrimSpace(raw); len(t) == 0 || t[0] != '{' {
		return nil, invalidAt(op, path+"the settings are a JSON object")
	}
	if err := (rejection{rules: inputRules(), op: op}).check(raw, input, path); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, s, json.RejectUnknownMembers(true)); err != nil {
		return nil, invalidAt(op, path+err.Error())
	}
	c := &checker{path: path, op: op}
	s.normalize(c)
	if c.err != nil {
		return nil, c.err
	}
	return s, nil
}

// Marshal writes settings in one form: the same settings give the same bytes.
func Marshal(s Settings) ([]byte, error) {
	raw, err := json.Marshal(s, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("write recipe settings: %w", err)
	}
	return raw, nil
}

// Equal reports whether two settings say the same. The order of the keys of a JSON value and
// the way a number is written do not count: the database keeps neither.
func Equal(a, b Settings) (bool, error) {
	x, err := compared(a)
	if err != nil {
		return false, err
	}
	y, err := compared(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(x, y), nil
}

// compared is Marshal with the keys of every object in one order and every number in one form.
func compared(s Settings) ([]byte, error) {
	raw, err := Marshal(s)
	if err != nil {
		return nil, err
	}
	v := jsontext.Value(raw)
	return comparedValue(v)
}

// comparedValue is a JSON value with the keys of every object in one order and every number in
// one form. It does not change v.
func comparedValue(v jsontext.Value) ([]byte, error) {
	out := v.Clone()
	// An integer keeps every digit: the canonical form of a number is a float64.
	if err := out.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
		return nil, fmt.Errorf("write recipe settings: %w", err)
	}
	return exactNumbers(out)
}

// exactNumbers writes each number of v as its digits and exponent, so that a number is one
// text however it was written and keeps every digit.
func exactNumbers(v jsontext.Value) ([]byte, error) {
	var out bytes.Buffer
	dec, enc := jsontext.NewDecoder(bytes.NewReader(v)), jsontext.NewEncoder(&out)
	for dec.PeekKind() != 0 {
		token, err := dec.ReadToken()
		if err != nil {
			return nil, fmt.Errorf("read recipe settings: %w", err)
		}
		if token.Kind() == '0' {
			err = enc.WriteValue(jsontext.Value(exactNumber(token.String())))
		} else {
			err = enc.WriteToken(token)
		}
		if err != nil {
			return nil, fmt.Errorf("write recipe settings: %w", err)
		}
	}
	return out.Bytes(), nil
}

// exactNumber is a JSON number as its digits without zeros at either end and the power of ten
// they are multiplied by; zero is "0", with no sign.
func exactNumber(number string) string {
	digits, negative := strings.CutPrefix(number, "-")
	power := 0
	if i := strings.IndexAny(digits, "eE"); i >= 0 {
		// A JSON exponent that does not fit an int is left as written.
		n, err := strconv.Atoi(digits[i+1:])
		if err != nil {
			return number
		}
		digits, power = digits[:i], n
	}
	whole, fraction, _ := strings.Cut(digits, ".")
	digits = strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "0"
	}
	trimmed := strings.TrimRight(digits, "0")
	power += len(digits) - len(trimmed) - len(fraction)
	if negative {
		trimmed = "-" + trimmed
	}
	return trimmed + "e" + strconv.Itoa(power)
}
