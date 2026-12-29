package resourceopts

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	// BootstrapEnvironName is the name the bootstrap script of a kernel is kept under, so no
	// environment variable takes it.
	BootstrapEnvironName = "bootstrap.sh"
	// maxEnvironNameLength is the longest key a Kubernetes Secret holds.
	maxEnvironNameLength = 253
)

// EnvironNameRefusal returns why no kernel can be made with an environment variable of the
// name, and "" for a name a kernel takes: a key a Kubernetes Secret may hold that is also a
// Kubernetes environment variable name, and not BootstrapEnvironName. A session request has a
// narrower rule of its own.
func EnvironNameRefusal(name string) string {
	if name == BootstrapEnvironName {
		return "the environ key " + strconv.Quote(name) + " is reserved for the bootstrap script"
	}
	pattern := regexp.MustCompile(`^[-._a-zA-Z][-._a-zA-Z0-9]*$`)
	if len(name) > maxEnvironNameLength || !pattern.MatchString(name) || name == "." || strings.HasPrefix(name, "..") {
		return "the environ key " + strconv.Quote(name) + " is not a valid name"
	}
	return ""
}

// EnvironRefusal is EnvironNameRefusal of the first refused name of the JSON object raw, in
// the order of the names. Its values are not read into the answer. raw that is no object has no
// name: the caller checks the form.
func EnvironRefusal(raw []byte) string {
	var environ map[string]json.RawMessage
	if err := json.Unmarshal(raw, &environ); err != nil {
		return ""
	}
	for _, name := range slices.Sorted(maps.Keys(environ)) {
		if why := EnvironNameRefusal(name); why != "" {
			return why
		}
	}
	return ""
}

// SplitEnviron returns the JSON object raw without the names EnvironNameRefusal refuses, and
// those names in order. raw with no refused name, or that is no object, is returned as it is.
func SplitEnviron(raw []byte) (kept []byte, refused []string) {
	var environ map[string]json.RawMessage
	if err := json.Unmarshal(raw, &environ); err != nil {
		return raw, nil
	}
	for _, name := range slices.Sorted(maps.Keys(environ)) {
		if EnvironNameRefusal(name) != "" {
			refused = append(refused, name)
			delete(environ, name)
		}
	}
	if len(refused) == 0 {
		return raw, nil
	}
	kept, err := json.Marshal(environ)
	if err != nil {
		return raw, nil
	}
	return kept, refused
}
