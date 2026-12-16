package notificationrule

import (
	"encoding/json"
	"fmt"
	"io"
	"text/template"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The rule types. The sender of the worker (internal/domain/notificationdispatch) knows the
// same names.
const (
	RuleSessionStarted            = "session.started"
	RuleSessionTerminated         = "session.terminated"
	RuleArtifactDownloadCompleted = "artifact.download.completed"
	RuleDeploymentStateChanged    = "deployment.state.changed"
)

// TypeInfo is a rule type as the API lists it: the name, what it selects and the JSON Schema of
// the data a message template reads as `.Data`.
type TypeInfo struct {
	Name        string
	Description string
	DataSchema  json.RawMessage
}

// ruleType is a rule type and the keys of its data. The keys are the ones the sender of the
// worker fills (internal/store/worker/notification), so a template that names a key the sender
// does not fill is refused when it is stored.
type ruleType struct {
	name        string
	description string
	keys        []string
}

func ruleTypes() []ruleType {
	session := []string{"session_id", "session_name", "session_type", "cluster_mode", "status"}
	return []ruleType{
		{RuleSessionStarted, "A session is running.", session},
		{RuleSessionTerminated, "A session is terminated.", session},
		{RuleArtifactDownloadCompleted, "The download of an artifact revision is completed or failed.", []string{
			"artifact_id", "artifact_name", "artifact_type", "registry_type", "registry_id", "version", "status", "success",
			"digest", "verification_result",
		}},
		{RuleDeploymentStateChanged, "The state of a deployment changed.", []string{
			"deployment_id", "deployment_name", "domain", "project_id", "resource_group", "from_status", "to_status",
			"transition_result", "event_timestamp", "endpoint_id", "endpoint_name",
		}},
	}
}

func ruleTypeOf(name string) (ruleType, bool) {
	for _, t := range ruleTypes() {
		if t.name == name {
			return t, true
		}
	}
	return ruleType{}, false
}

// Types lists the rule types in the order the sender knows them.
func Types() []TypeInfo {
	all := ruleTypes()
	out := make([]TypeInfo, len(all))
	for i, t := range all {
		out[i] = TypeInfo{Name: t.name, Description: t.description, DataSchema: dataSchema(t.keys)}
	}
	return out
}

// schemaDoc is the JSON Schema of the data of a rule type.
type schemaDoc struct {
	Type                 string                `json:"type"`
	Properties           map[string]schemaProp `json:"properties"`
	Required             []string              `json:"required"`
	AdditionalProperties bool                  `json:"additionalProperties"`
}

type schemaProp struct {
	Type string `json:"type"`
}

// dataSchema is the JSON Schema of the data of a rule type: an object of strings with every
// key present.
func dataSchema(keys []string) json.RawMessage {
	doc := schemaDoc{Type: "object", Properties: make(map[string]schemaProp, len(keys)), Required: keys}
	for _, k := range keys {
		doc.Properties[k] = schemaProp{Type: "string"}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

// templateVars are the values a message template reads, as the sender of the worker gives them.
type templateVars struct {
	RuleType  string
	Timestamp string
	Data      map[string]string
}

// CheckTemplate returns invalid input for a rule type that is not one of Types and for a
// template that does not parse or reads a value the rule type does not have. It renders the
// template as the worker does (text/template, a missing key is an error) over a value for each
// key of the rule type.
func CheckTemplate(op errcode.Operation, typeName, source string) error {
	t, ok := ruleTypeOf(typeName)
	if !ok {
		return Invalid(op, fmt.Sprintf("%q is not a rule type", typeName))
	}
	data := make(map[string]string, len(t.keys))
	for _, k := range t.keys {
		data[k] = "x"
	}
	vars := templateVars{RuleType: typeName, Timestamp: "2006-01-02T15:04:05Z", Data: data}
	tpl, err := template.New("message").Option("missingkey=error").Parse(source)
	if err == nil {
		err = tpl.Execute(io.Discard, vars)
	}
	if err != nil {
		return Invalid(op, "message_template is not valid: "+err.Error())
	}
	return nil
}
