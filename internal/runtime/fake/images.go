package fake

import (
	"context"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/agent"
)

// NoSuchImage is the answer for an image the runtime does not have, as docker answers.
const NoSuchImage = "No such image: "

// Images is the fake runtime of the images on the disk of the agents. Build it with NewImages.
type Images struct {
	mu       sync.Mutex
	deleted  map[string]bool
	purges   map[string]int
	reject   map[string]string
	failNext error
}

// NewImages returns a runtime that has deleted nothing.
func NewImages() *Images {
	return &Images{deleted: map[string]bool{}, purges: map[string]int{}, reject: map[string]string{}}
}

// PurgeImages deletes the images of the call and answers for each of them. An image that was
// deleted before answers No such image, and one that Reject named answers its message and stays.
func (i *Images) PurgeImages(_ context.Context, c agent.PurgeImagesCall) ([]agent.PurgeImageReply, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := i.takeFailure(); err != nil {
		return nil, err
	}
	replies := make([]agent.PurgeImageReply, 0, len(c.Images))
	for _, img := range c.Images {
		i.purges[img]++
		switch msg, ok := i.reject[img]; {
		case ok:
			replies = append(replies, agent.PurgeImageReply{Image: img, Error: msg})
		case i.deleted[img]:
			replies = append(replies, agent.PurgeImageReply{Image: img, Error: NoSuchImage + img})
		default:
			i.deleted[img] = true
			replies = append(replies, agent.PurgeImageReply{Image: img})
		}
	}
	return replies, nil
}

func (i *Images) takeFailure() error {
	err := i.failNext
	i.failNext = nil
	return err
}

// FailNext makes the next call fail with err, as a runtime that is not reachable.
func (i *Images) FailNext(err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.failNext = err
}

// Reject makes the requests for the image answer with the message, as an image a container uses.
func (i *Images) Reject(image, message string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.reject[image] = message
}

// Purges returns the number of purge requests the runtime got for the image.
func (i *Images) Purges(image string) int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.purges[image]
}

// Deleted tells whether the runtime deleted the image.
func (i *Images) Deleted(image string) bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.deleted[image]
}
