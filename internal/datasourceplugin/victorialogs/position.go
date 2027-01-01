package victorialogs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/lablup/backend.ai/internal/domain/logquery"
)

const (
	// maxPositionBytes is the longest Position read.
	maxPositionBytes = 256
	// maxSkip is the most lines of one time a Position skips, as the store holds them in memory.
	maxSkip = 1_000_000
	// addressIDBytes is the length of the hash that names an address.
	addressIDBytes = 8
)

// position is what a logquery.Position of the plugin holds.
type position struct {
	// Address is the hash of the address that was read.
	Address string `json:"a"`
	// Time is the time of the last line read.
	Time time.Time `json:"t"`
	// Skip is the number of lines of Time read so far.
	Skip int `json:"n"`
}

func addressID(address string) string {
	sum := sha256.Sum256([]byte(address))
	return hex.EncodeToString(sum[:addressIDBytes])
}

// resume reads the Position of a client and returns the page after it, with no query.
func (s *source) resume(after logquery.Position) (page, error) {
	var p position
	var none page
	if len(after) > maxPositionBytes {
		return none, logquery.InvalidPosition(nil)
	}
	if err := json.Unmarshal(after, &p); err != nil {
		return none, logquery.InvalidPosition(err)
	}
	if !isAddressID(p.Address) || p.Time.IsZero() || p.Skip < 1 || p.Skip > maxSkip {
		return none, logquery.InvalidPosition(nil)
	}
	for _, address := range s.addresses {
		if addressID(address) == p.Address {
			return page{address: address, after: p}, nil
		}
	}
	return none, logquery.InstanceChanged(errors.New("the address of the position is not in query_urls"))
}

// isAddressID reports whether id has the form addressID gives.
func isAddressID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == addressIDBytes
}
