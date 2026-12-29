//go:build integration

package integration

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// The names of the resources the scenarios use. The defaults are those of
// scripts/k8s-local-stack.sh with its default cluster name.
const (
	envProject       = "INTEGRATION_PROJECT"
	envImage         = "INTEGRATION_IMAGE"
	envResourceGroup = "INTEGRATION_RESOURCE_GROUP"

	defaultProject       = "default"
	defaultImage         = "bai-local-kernel-bai-local:1"
	defaultResourceGroup = "default"

	pollInterval   = time.Second
	cleanupTimeout = 5 * time.Minute
)

// ProjectID returns the id of the project INTEGRATION_PROJECT names.
func (c Caller) ProjectID(ctx context.Context) (string, error) {
	return c.idByName(ctx, "/v2/projects/search", cmp.Or(os.Getenv(envProject), defaultProject))
}

// ImageID returns the id of the image INTEGRATION_IMAGE names.
func (c Caller) ImageID(ctx context.Context) (string, error) {
	return c.idByName(ctx, "/v2/images/search", cmp.Or(os.Getenv(envImage), defaultImage))
}

// ResourceGroupID returns the id of the resource group INTEGRATION_RESOURCE_GROUP names.
func (c Caller) ResourceGroupID(ctx context.Context) (string, error) {
	return c.idByName(ctx, "/v2/resource-groups/search", cmp.Or(os.Getenv(envResourceGroup), defaultResourceGroup))
}

func (c Caller) idByName(ctx context.Context, path, name string) (string, error) {
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	in := map[string]any{"filter": map[string]any{"name": map[string]any{"equals": name}}}
	if err := c.REST(ctx, Route{Method: http.MethodPost, Path: path}, in, &page); err != nil {
		return "", err
	}
	if len(page.Items) != 1 {
		return "", fmt.Errorf("%s: %d items are named %q, want 1", path, len(page.Items), name)
	}
	return page.Items[0].ID, nil
}

// Wait calls done every second until it returns true or an error, or ctx ends.
func Wait(ctx context.Context, done func(context.Context) (bool, error)) error {
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	for {
		ok, err := done(ctx)
		if err != nil || ok {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait: %w", ctx.Err())
		case <-tick.C:
		}
	}
}

// Cleanup removes a resource when the test ends, passed or failed. The context outlives the one
// of the test, and an error of remove fails the test without stopping the other cleanups.
func Cleanup(t *testing.T, remove func(context.Context) error) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		if err := remove(ctx); err != nil {
			t.Error(err)
		}
	})
}
