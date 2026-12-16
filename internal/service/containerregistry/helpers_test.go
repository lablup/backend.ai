package registryservice_test

import (
	"fmt"

	registryservice "github.com/lablup/backend.ai/internal/service/containerregistry"
)

func registryOptions() registryservice.Options { return registryservice.Options{} }

func sprint(v any) string { return fmt.Sprintf("%+v %v %#v", v, v, v) }
