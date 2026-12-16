package containerregistryservice_test

import (
	"fmt"

	containerregistryservice "github.com/lablup/backend.ai/internal/service/containerregistry"
)

func registryOptions() containerregistryservice.Options { return containerregistryservice.Options{} }

func sprint(v any) string { return fmt.Sprintf("%+v %v %#v", v, v, v) }
