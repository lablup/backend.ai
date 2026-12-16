package agent

import (
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxPurgeImages is the number of images one image purge request names.
const MaxPurgeImages = 100

// PurgeStatus is the status of an image purge request.
type PurgeStatus string

// The statuses. The API server inserts a pending request; the worker sets succeeded when the
// runtime deleted every image and failed otherwise.
const (
	PurgePending   PurgeStatus = "pending"
	PurgeSucceeded PurgeStatus = "succeeded"
	PurgeFailed    PurgeStatus = "failed"
)

// PurgeImagesInput is the request to delete images from the disk of an agent. The images in the
// database stay.
type PurgeImagesInput struct {
	ID       entity.AgentID
	ImageIDs []entity.ImageID
	// Force deletes an image a stopped container uses or an image with other tags.
	Force bool
	// NoPrune keeps the untagged parent images.
	NoPrune bool
}

// Validate checks the input: one to MaxPurgeImages images, none twice.
func (in PurgeImagesInput) Validate() error {
	if len(in.ImageIDs) == 0 || len(in.ImageIDs) > MaxPurgeImages {
		return Invalid(errcode.Update, fmt.Sprintf("image_ids has %d items, want 1 to %d", len(in.ImageIDs), MaxPurgeImages))
	}
	seen := make(map[entity.ImageID]struct{}, len(in.ImageIDs))
	for _, id := range in.ImageIDs {
		if _, ok := seen[id]; ok {
			return Invalid(errcode.Update, "image_ids names the image "+id.UUID().String()+" twice")
		}
		seen[id] = struct{}{}
	}
	return nil
}

// MaxPurgeErrorLength is the number of characters of an error the database keeps for a request or
// an image. A longer error is cut.
const MaxPurgeErrorLength = 4096

// PurgeImage is one image of a request, in the order of the request: the canonical name the
// runtime deletes by at the time of the request and, once the runtime answered, the reason it did
// not delete the image. ImageID is nil once the image row is deleted.
type PurgeImage struct {
	ImageID *uuid.UUID
	Name    string
	Error   string
}

// PurgeRequest is a pending image purge request of an agent. Expired tells that it has been
// pending for longer than the expiry the store was asked with.
type PurgeRequest struct {
	ID      uuid.UUID
	AgentID entity.AgentID
	Images  []PurgeImage
	Force   bool
	NoPrune bool
	Expired bool
}

// PurgeImagesCall is what the runtime of an agent is asked: the canonical names of the images
// to delete, each once, and the flags.
type PurgeImagesCall struct {
	AgentID entity.AgentID
	Images  []string
	Force   bool
	NoPrune bool
}

// PurgeImageReply is the answer of the runtime for one image. An empty Error means the image
// was deleted.
type PurgeImageReply struct {
	Image string
	Error string
}

// Call returns the call the runtime is asked for the request. An image named twice is asked once.
func (r PurgeRequest) Call() PurgeImagesCall {
	c := PurgeImagesCall{AgentID: r.AgentID, Force: r.Force, NoPrune: r.NoPrune, Images: make([]string, 0, len(r.Images))}
	for _, img := range r.Images {
		if !slices.Contains(c.Images, img.Name) {
			c.Images = append(c.Images, img.Name)
		}
	}
	return c
}

// Settle returns the status and the images after the runtime answered. The status is succeeded
// when every image of the request has a reply with no error, and failed otherwise; an image with
// no reply is failed.
func (r PurgeRequest) Settle(replies []PurgeImageReply) (PurgeStatus, []PurgeImage) {
	byName := make(map[string]string, len(replies))
	for _, rep := range replies {
		byName[rep.Image] = rep.Error
	}
	status := PurgeSucceeded
	out := make([]PurgeImage, len(r.Images))
	for i, img := range r.Images {
		img.Error = ""
		msg, ok := byName[img.Name]
		switch {
		case !ok:
			img.Error = "the runtime gave no answer for the image"
		case msg != "":
			img.Error = msg
		}
		if img.Error != "" {
			status = PurgeFailed
		}
		out[i] = img
	}
	return status, out
}

// PurgeAnswer is what ends a request: the status, the images with their errors (none leaves the
// images as they are) and the reason the runtime was not reached or the request was not sent.
type PurgeAnswer struct {
	ID      uuid.UUID
	Status  PurgeStatus
	Images  []PurgeImage
	Message string
}

// CutError returns s as a text the database stores: an invalid byte becomes U+FFFD, a NUL is
// removed, and the text is cut to MaxPurgeErrorLength characters.
func CutError(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
	if r := []rune(s); len(r) > MaxPurgeErrorLength {
		return string(r[:MaxPurgeErrorLength])
	}
	return s
}
