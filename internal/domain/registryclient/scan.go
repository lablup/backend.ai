package registryclient

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// ScanTarget is what the registry call of a scan needs.
type ScanTarget struct {
	ID          entity.ContainerRegistryNamespaceScanID
	NamespaceID entity.ContainerRegistryNamespaceID
	// Reference is empty for a scan of the whole namespace.
	Reference string
	// Cursor is empty for the first page.
	Cursor string
	Server Target
	// RegistryName is the name of the registry server, the registry of the images it holds.
	RegistryName string
}

// ScanPage is one page the registry returned for a scan.
type ScanPage struct {
	Target ScanTarget
	Page   Page
}

// ScanPageQuery are the arguments of the search for the scans to read a page of.
type ScanPageQuery struct {
	Base, Max time.Duration
	// Deadline is how long a scan may run, counted from its creation.
	Deadline time.Duration
	// Skip are the scans the Action read a page of within the poll interval.
	Skip  []entity.ContainerRegistryNamespaceScanID
	Limit int
}

// ScanFailure is a failed attempt to read a page of a scan.
type ScanFailure struct {
	ID      entity.ContainerRegistryNamespaceScanID
	Code    string
	Message string
}
