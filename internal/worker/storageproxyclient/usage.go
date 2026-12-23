package storageproxyclient

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

const (
	pathRefreshUsage = "/v1/usage/refresh"
	pathReadUsage    = "/v1/usage"

	// codeUsageNotFound and codeUsageTooLarge are the error codes of readUsage for a volume with no
	// usage file and for a usage file over the size limit.
	codeUsageNotFound = "storage-proxy-usage_read_not-found"
	codeUsageTooLarge = "storage-proxy-usage-size_read_bad-request"
)

// Volumes returns the names of the volumes the configured Storage Proxies serve, sorted.
func (c *Client) Volumes() []string { return slices.Sorted(maps.Keys(c.byVolume)) }

// RefreshUsage requests the computation of the usage of the quota scopes of the volume, as
// operationID (storageproxy.UsageOperationID).
func (c *Client) RefreshUsage(ctx context.Context, volume, operationID string) (vfolder.Status, error) {
	t, err := c.target(volume)
	if err != nil {
		return vfolder.Status{}, err
	}
	return c.submit(ctx, t, pathRefreshUsage, storageproxy.Request{
		OperationID: operationID, Operation: storageproxy.OperationRefreshUsage, StorageProxyID: t.cfg.ID, Volume: volume,
	})
}

// ReadUsage reads the usage file of the volume and verifies it: signed with a worker key, of this
// Storage Proxy and of the volume. A file that is missing, too large, unsigned or otherwise not
// valid is the Invalid of the result; the error is a Storage Proxy that did not answer it, and the
// read can be tried again.
func (c *Client) ReadUsage(ctx context.Context, volume string) (storagevolume.UsageRead, error) {
	t, err := c.target(volume)
	if err != nil {
		return storagevolume.UsageRead{}, err
	}
	set, err := c.keySet(ctx, t)
	if err != nil {
		return storagevolume.UsageRead{}, err
	}
	u := strings.TrimRight(t.cfg.URL, "/") + pathReadUsage + "?" + url.Values{"volume": {volume}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return storagevolume.UsageRead{}, fmt.Errorf("build the request to the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	req.Header.Set("Accept", "application/octet-stream, application/problem+json")
	res, err := c.send(t, req)
	switch {
	case res.tooLarge:
		return storagevolume.UsageRead{Invalid: err.Error()}, nil
	case err != nil:
		return storagevolume.UsageRead{}, err
	case res.status != http.StatusOK:
		failure := res.failure(t, "the usage read")
		if res.problem.code == codeUsageNotFound || res.problem.code == codeUsageTooLarge {
			return storagevolume.UsageRead{Invalid: failure.Error()}, nil
		}
		return storagevolume.UsageRead{}, failure
	}
	usage, err := set.verifier.VerifyUsage(res.body, storageproxy.ExpectedUsage{StorageProxyID: t.cfg.ID, Volume: volume})
	if err != nil {
		return storagevolume.UsageRead{Invalid: fmt.Sprintf("the usage of the Storage Proxy %s: %s", t.cfg.Name, err)}, nil
	}
	return storagevolume.UsageRead{Usages: storagevolume.ScopeUsages{ComputedAt: usage.UpdatedAt, Bytes: usage.Scopes}}, nil
}
