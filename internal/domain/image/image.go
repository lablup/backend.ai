package image

import (
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// Type is the type category of an image.
type Type string

// The image types.
const (
	TypeCompute Type = "compute"
	TypeSystem  Type = "system"
	TypeService Type = "service"
)

// Label is one label the scan read from an image.
type Label struct {
	Key   string
	Value string
}

// LabelOverride is one label an administrator set. A nil Value means a session does not use
// the label.
type LabelOverride struct {
	Key   string
	Value *string
}

// ResourceLimit is the minimum and the maximum of one resource slot a session of the image
// takes, as decimal numbers. A nil bound is none.
type ResourceLimit struct {
	SlotName string
	Min      *string
	Max      *string
}

// Image is an image as the layers exchange it.
type Image struct {
	ID entity.ImageID
	// Name is the canonical name.
	Name string
	// RegistryHost is the host of the registry in the canonical name.
	RegistryHost string
	Project      *string
	// Image is the namespace and the path within the registry.
	Image        string
	Tag          *string
	Architecture string
	ConfigDigest string
	SizeBytes    int64
	IsLocal      bool
	Type         Type
	// Accelerators are the accelerator types the image supports, in the stored order.
	Accelerators []string
	// Labels are the labels the last scan read. LabelOverrides are the labels an
	// administrator set: a session takes the value of a key from there first.
	Labels         []Label
	LabelOverrides []LabelOverride
	ResourceLimits []ResourceLimit
	// Entrypoint and Cmd are those of the image config. Nil is a value no scan has read or one
	// that cannot be kept; an image that has none has an empty list.
	Entrypoint []string
	Cmd        []string
	Customized bool
	// CreatorID is nil where the image is not customized or the user is gone.
	CreatorID   *entity.UserID
	NamespaceID entity.ContainerRegistryNamespaceID
	// State is ready or deleted, which the API changes, or purging, which the worker sets.
	State lifecycle.State
	// DesiredState is the purge request, lifecycle.NoRequest while there is none.
	DesiredState lifecycle.DesiredState
	LastUsedAt   time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ScanReference is the reference of the one image and tag a namespace scan reads for the
// image: `<repository>:<tag>`, the form of a registry webhook event. Image is
// `<namespace>/<repository>`, so the namespace (Project) is cut off. An image with no tag has no
// reference and is an invalid input.
func (i Image) ScanReference() (string, error) {
	if i.Tag == nil || *i.Tag == "" {
		return "", invalid(errcode.Update, "an image with no tag has no scan reference")
	}
	repo := i.Image
	if i.Project != nil && *i.Project != "" {
		repo = strings.TrimPrefix(repo, *i.Project+"/")
	}
	return repo + ":" + *i.Tag, nil
}

// Alias is an alias of an image, another name that finds it.
type Alias struct {
	ID      entity.ImageAliasID
	ImageID entity.ImageID
	Alias   string
}

// EntityType is the entity type of an image.
func EntityType() entity.Type { return entity.ImageKind{}.Type() }

// PurgeResult is what the purge of a batch of images found: the images it deleted. An image
// in no list moved before the purge.
type PurgeResult struct {
	Purged []entity.ImageID
}
