package oauthkit

import (
	"encoding/json"
	"fmt"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// EndpointRule is the validation error of an address that CheckEndpoint rejects, as the field error
// of the settings of an instance.
func EndpointRule(path, value string, allowHTTP bool) entityext.FieldErrors {
	if err := CheckEndpoint(path, value, allowHTTP); err != nil {
		return entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: err.Error()}}
	}
	return nil
}

// DescriptorOf makes the Descriptor of a kind from the struct of its settings and the struct of its
// secret. The shapes are fixed structs: a failure here is a programming error.
func DescriptorOf[S, K any](name entityext.Name, rules func(S) entityext.FieldErrors) authplugin.Descriptor {
	settings, err := entityext.NewShape[S](rules)
	if err != nil {
		panic(fmt.Errorf("%s settings shape: %w", name, err))
	}
	secret, err := entityext.NewShape[K](nil)
	if err != nil {
		panic(fmt.Errorf("%s secret shape: %w", name, err))
	}
	return authplugin.Descriptor{Name: name, Settings: settings, Secret: secret, Claims: []string{"groups", "roles"}}
}

// ClientSecret reads the client secret of an instance; an instance with no secret is a public client.
func ClientSecret(raw json.RawMessage) (string, error) {
	if raw == nil {
		return "", nil
	}
	var v struct {
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	return v.ClientSecret, nil
}
