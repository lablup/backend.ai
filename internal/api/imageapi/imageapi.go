package imageapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Ops are the operations of the image the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Getter[entity.ImageID, image.Image]
	capability.Updater[entity.ImageID, image.UpdateInput, image.UpdateItem, image.Image]
	capability.SoftDeleter[entity.ImageID, image.Image]
	capability.Purger[entity.ImageID, image.Image]
	capability.GlobalOffsetSearcher[image.SearchInput, image.Image]
	capability.ScopedOffsetSearcher[entity.ContainerRegistryNamespaceID, image.SearchInput, image.Image]
	capability.GlobalAggregator[image.AggregateInput]
	// PublicSearch searches the images of the public namespaces.
	PublicSearch(ctx context.Context, in image.SearchInput) (query.Result[image.Image], error)
	// SearchOfProject searches the images a project may use (the public namespaces and those of
	// the project and its domain) under the READ of the project.
	SearchOfProject(ctx context.Context, id entity.ProjectID, in image.SearchInput) (query.Result[image.Image], error)
	// SearchInstalled searches the images installed on an agent: it needs the READ of the agent.
	SearchInstalled(ctx context.Context, id entity.AgentID, in image.SearchInput) (query.Result[image.Image], error)
	// ListUnderNamespaces reads one page of the images under each namespace of the input; the
	// list of a namespace the caller may not read is empty.
	ListUnderNamespaces(ctx context.Context, in image.NamespaceListInput) ([]image.NamespaceList, error)
	// ListAliases reads one page of the aliases under each image of the input; an image the
	// caller may not read is in Failed. GetAliases reads the same from the primary.
	ListAliases(ctx context.Context, in image.AliasListInput) (query.Partial[entity.ImageID, image.AliasList], error)
	GetAliases(ctx context.Context, in image.AliasListInput) (query.Partial[entity.ImageID, image.AliasList], error)
	// ListSessions reads one page of the sessions that run the image under the READ of the image.
	ListSessions(ctx context.Context, id entity.ImageID, in session.SearchInput) (query.Result[session.Session], error)
	// AddAlias adds an alias to an image and RemoveAlias removes it (a superadmin).
	AddAlias(ctx context.Context, in image.AddAliasInput) (image.Alias, error)
	RemoveAlias(ctx context.Context, id entity.ImageAliasID) (image.Alias, error)
}

// OptionalList is a list of the REST answer that may not be known: nil, a null in the answer,
// for a nil list and the list, empty or not, otherwise.
func OptionalList(list []string) *[]string {
	if list == nil {
		return nil
	}
	return &list
}

// ScanOps is what asks for the scan of a container registry namespace.
type ScanOps interface {
	Request(ctx context.Context, id entity.ContainerRegistryNamespaceID, in registrynamespace.ScanInput) (registrynamespace.Scan, error)
}

// RequestScan asks for the scan of the namespace of the image with the reference of the image
// and its tag, and returns the scan row without waiting for the worker. The image is read first,
// so an image the caller may not read is as if it did not exist.
func RequestScan(ctx context.Context, images Ops, scans ScanOps, id entity.ImageID) (registrynamespace.Scan, error) {
	img, err := images.Get(ctx, id)
	if err != nil {
		return registrynamespace.Scan{}, err
	}
	ref, err := img.ScanReference()
	if err != nil {
		return registrynamespace.Scan{}, err
	}
	return scans.Request(ctx, img.NamespaceID, registrynamespace.ScanInput{Reference: &ref})
}

// InstalledAgentsOps is what reads the agents an image is installed on and records the request
// to delete images from an agent (the agent store).
type InstalledAgentsOps interface {
	// PurgeImages records the request to delete images from the disk of an agent (a superadmin).
	PurgeImages(ctx context.Context, in agent.PurgeImagesInput) (agent.Agent, error)
	InstalledAgents(ctx context.Context, image entity.ImageID, page query.Page) (query.Result[agent.Agent], error)
}

// InstalledAgents reads one page of the agents the image is installed on. A caller that may not
// read the agents gets an empty page.
func InstalledAgents(ctx context.Context, agents InstalledAgentsOps, id entity.ImageID, page query.Page) (query.Result[agent.Agent], error) {
	res, err := agents.InstalledAgents(ctx, id, page)
	if err != nil {
		if status, _ := problem.Of(err); status == http.StatusForbidden {
			return query.Result[agent.Agent]{Items: []agent.Agent{}}, nil
		}
		return query.Result[agent.Agent]{}, err
	}
	return res, nil
}

// UnsupportedIncludeEmpty is the message of an enum group that sets includeEmpty: the
// aggregate does not return the enum values with no rows yet.
const UnsupportedIncludeEmpty = "includeEmpty of a group is not supported"

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(image.EntityType(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(image.EntityType(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
