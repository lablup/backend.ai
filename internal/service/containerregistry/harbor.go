package containerregistryservice

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

const (
	typeHarbor2 = "harbor2"
	// harborUnlimited is the storage quota of a project that has no limit.
	harborUnlimited = -1
)

// harborQuota is the quota entity of a Harbor project.
type harborQuota struct {
	ID   int `json:"id"`
	Hard struct {
		Storage int64 `json:"storage"`
	} `json:"hard"`
}

// harborCall returns the call of the target when its type is harbor2.
func (c *Client) harborCall(t registryclient.Target) (*call, error) {
	if t.Type != typeHarbor2 {
		return nil, fmt.Errorf("the registry type %q: %w", t.Type, registryclient.ErrUnsupported)
	}
	k, err := c.newCall(t)
	if err != nil {
		return nil, err
	}
	k.header = basicHeader(t.Credential)
	return k, nil
}

// quotaOf reads the quota entity of the project of the target.
func (k *call) quotaOf(ctx context.Context) (harborQuota, error) {
	project := url.PathEscape(k.t.Namespace)
	type projectAnswer struct {
		ProjectID int `json:"project_id"`
	}
	target, err := k.resolveEscaped(harborV2+"/projects/"+project, nil)
	if err != nil {
		return harborQuota{}, err
	}
	p, err := getJSON[projectAnswer](ctx, k, target, k.header)
	if err != nil {
		return harborQuota{}, contextual(err, fmt.Sprintf("read the project %q", k.t.Namespace))
	}
	q := url.Values{"reference": {"project"}, "reference_id": {strconv.Itoa(p.ProjectID)}}
	quotas, err := getJSON[[]harborQuota](ctx, k, k.resolve(harborV2+"/quotas", q), k.header)
	if err != nil {
		return harborQuota{}, contextual(err, fmt.Sprintf("read the quota of the project %q", k.t.Namespace))
	}
	switch len(quotas) {
	case 0:
		return harborQuota{}, fmt.Errorf("the project %q has no quota entity", k.t.Namespace)
	case 1:
		return quotas[0], nil
	}
	return harborQuota{}, fmt.Errorf("the project %q has %d quota entities", k.t.Namespace, len(quotas))
}

// Quota reads the storage quota of the Harbor project of the target.
func (c *Client) Quota(parent context.Context, t registryclient.Target) (registryclient.Quota, error) {
	ctx, cancel := context.WithTimeout(parent, c.o.CallLimit)
	defer cancel()
	k, err := c.harborCall(t)
	if err != nil {
		return registryclient.Quota{}, err
	}
	q, err := k.quotaOf(ctx)
	if err != nil {
		return registryclient.Quota{}, err
	}
	if q.Hard.Storage == harborUnlimited {
		return registryclient.Quota{}, nil
	}
	limit := q.Hard.Storage
	return registryclient.Quota{LimitBytes: &limit}, nil
}

// SetQuota sets the storage quota of the Harbor project of the target.
func (c *Client) SetQuota(ctx context.Context, t registryclient.Target, limitBytes int64) error {
	return c.putQuota(ctx, t, limitBytes)
}

// DeleteQuota removes the storage quota of the Harbor project of the target.
func (c *Client) DeleteQuota(ctx context.Context, t registryclient.Target) error {
	return c.putQuota(ctx, t, harborUnlimited)
}

func (c *Client) putQuota(parent context.Context, t registryclient.Target, storage int64) error {
	ctx, cancel := context.WithTimeout(parent, c.o.CallLimit)
	defer cancel()
	k, err := c.harborCall(t)
	if err != nil {
		return err
	}
	q, err := k.quotaOf(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]map[string]int64{"hard": {"storage": storage}})
	if err != nil {
		return err
	}
	h := k.header.Clone()
	if h == nil {
		h = http.Header{}
	}
	h.Set("Content-Type", "application/json")
	put := request{method: http.MethodPut, target: k.resolve(harborV2+"/quotas/"+strconv.Itoa(q.ID), nil), header: h, body: body}
	if err := k.sendOnly(ctx, put); err != nil {
		return contextual(err, fmt.Sprintf("write the quota of the project %q", t.Namespace))
	}
	return nil
}

// DeleteTag deletes the artifact of the tag of a repository of the Harbor project of the
// target. A tag Harbor does not have is deleted already.
func (c *Client) DeleteTag(parent context.Context, t registryclient.Target, repository, tag string) error {
	ctx, cancel := context.WithTimeout(parent, c.o.CallLimit)
	defer cancel()
	k, err := c.harborCall(t)
	if err != nil {
		return err
	}
	// Harbor takes the repository as one path segment: its slashes are encoded twice.
	repo := url.PathEscape(url.PathEscape(repository))
	target, err := k.resolveEscaped(harborV2+"/projects/"+url.PathEscape(t.Namespace)+"/repositories/"+repo+"/artifacts/"+url.PathEscape(tag), nil)
	if err != nil {
		return err
	}
	err = k.sendOnly(ctx, request{method: http.MethodDelete, target: target, header: k.header})
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return contextual(err, fmt.Sprintf("delete %s:%s", repository, tag))
	}
	return nil
}
