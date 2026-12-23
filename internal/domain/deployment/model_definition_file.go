package deployment

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// ModelFolder is where the model definition file of a revision is: the folder of its model
// vfolder on a storage volume, and the path of the file the revision names. VolumeName is empty
// for a revision whose model vfolder cannot be read now, and Unreadable says why.
type ModelFolder struct {
	VolumeName   string
	Unreadable   string
	QuotaScopeID string
	VFolderID    entity.VFolderID
	RelativePath string
	// DefinitionPath is relative to the vfolder root. Empty means the default names.
	DefinitionPath string
}

// Candidates returns the paths the model definition file is looked for at, in order.
func (f ModelFolder) Candidates() []string {
	if p := f.DefinitionPath; p != "" {
		// `./m.yaml` and `conf//m.yaml` are cleaned. A path with `..` stays as it is, to be refused.
		if !slices.Contains(strings.Split(p, "/"), "..") {
			p = path.Clean(p)
		}
		return []string{p}
	}
	return []string{"model-definition.yaml", "model-definition.yml"}
}

// NormalizeDefinitionFile reads the JSON form of a model definition file as the manager reads the
// file: an empty health check (null or {}) is off, any other one is on unless it says otherwise,
// and a number or a boolean written as a string is read as one.
func NormalizeDefinitionFile(raw json.RawMessage) (json.RawMessage, error) {
	var tree map[string]json.RawMessage
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, fmt.Errorf("the model definition is not a mapping: %w", err)
	}
	if !hasDefinition(tree["models"]) {
		return raw, nil
	}
	var models []map[string]json.RawMessage
	if err := json.Unmarshal(tree["models"], &models); err != nil {
		return nil, fmt.Errorf("read the models: %w", err)
	}
	for _, m := range models {
		if err := normalizeService(m); err != nil {
			return nil, err
		}
	}
	b, err := json.Marshal(models)
	if err != nil {
		return nil, err
	}
	tree["models"] = b
	return json.Marshal(tree)
}

// normalizeService rewrites the service of a model in place.
func normalizeService(model map[string]json.RawMessage) error {
	service, err := snakeKeys(model["service"])
	if err != nil || service == nil {
		return err
	}
	if v, ok := service["port"]; ok {
		service["port"] = unquote(v)
	}
	if v, ok := service["health_check"]; ok {
		check, err := snakeKeys(v)
		if err != nil {
			return err
		}
		if len(check) == 0 {
			check = map[string]json.RawMessage{"enable": json.RawMessage("false")}
		} else if !hasDefinition(check["enable"]) {
			check["enable"] = json.RawMessage("true")
		}
		for _, key := range []string{"enable", "interval", "max_retries", "initial_delay", "max_wait_time", "expected_status_code"} {
			if v, ok := check[key]; ok {
				check[key] = unquote(v)
			}
		}
		if service["health_check"], err = json.Marshal(check); err != nil {
			return err
		}
	}
	model["service"], err = json.Marshal(service)
	return err
}

// unquote returns the number or the boolean a string holds; any other value as it is.
func unquote(v json.RawMessage) json.RawMessage {
	var s string
	if json.Unmarshal(v, &s) != nil {
		return v
	}
	if b, err := strconv.ParseBool(s); err == nil && (s == "true" || s == "false") {
		return json.RawMessage(strconv.FormatBool(b))
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		if out, err := json.Marshal(n); err == nil {
			return out
		}
	}
	return v
}

// ModelFileRequest is what the read of the model definition file of a new revision needs. Needed
// is false for a runtime variant that does not read the file of the model folder.
type ModelFileRequest struct {
	Needed bool
	Folder ModelFolder
}

// ModelFile is what the read of the model definition file of a model folder gave.
type ModelFile struct {
	// Asked is set when the file was looked for.
	Asked bool
	// Definition is the normalized definition of the file; nil for a folder with none.
	Definition json.RawMessage
	// Unreadable is why the folder was not looked into; empty for a folder that was.
	Unreadable string
	// Err is why the file could not be used. It answers a revision whose runtime variant reads
	// the file.
	Err error
}

// Between returns definitions, from the lowest priority to the highest, with the file over the
// ones of the preset and under the one of the request, which is the last when requested is set.
func (f ModelFile) Between(definitions []json.RawMessage, requested bool) []json.RawMessage {
	if f.Definition == nil {
		return definitions
	}
	at := len(definitions)
	if requested {
		at--
	}
	return slices.Insert(slices.Clone(definitions), at, f.Definition)
}

// Absence says why no file gave a definition.
func (f ModelFile) Absence() string {
	if f.Unreadable != "" {
		return "the model definition file is not read: " + f.Unreadable
	}
	return "there is no " + strings.Join(ModelFolder{}.Candidates(), " or ") + " in the model folder"
}
