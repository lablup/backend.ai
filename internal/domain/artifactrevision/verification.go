package artifactrevision

import (
	"encoding/json"
	"sort"
	"time"
)

// VerifierResult is the result of one verifier on the files of a revision.
type VerifierResult struct {
	Verifier        string
	Success         bool
	InfectedCount   int
	ScannedCount    int
	ScanTimeSeconds float64
	ScannedAt       time.Time
	Metadata        []KeyValue
	Error           *string
}

// KeyValue is one entry of the metadata of a verifier.
type KeyValue struct {
	Key   string
	Value string
}

type storedVerifier struct {
	Success         bool              `json:"success"`
	InfectedCount   int               `json:"infected_count"`
	ScannedCount    int               `json:"scanned_count"`
	ScanTimeSeconds float64           `json:"scan_time_seconds"`
	ScannedAt       time.Time         `json:"scanned_at"`
	Metadata        map[string]string `json:"metadata"`
	Error           *string           `json:"error"`
}

// VerifierResults reads the verification result of the revision, the verifiers by name. A
// revision that was not verified has none, and a value that is not the stored shape reads as none.
func (r Revision) VerifierResults() []VerifierResult {
	if len(r.VerificationResult) == 0 {
		return []VerifierResult{}
	}
	var stored struct {
		Verifiers map[string]storedVerifier `json:"verifiers"`
	}
	if err := json.Unmarshal(r.VerificationResult, &stored); err != nil {
		return []VerifierResult{}
	}
	names := make([]string, 0, len(stored.Verifiers))
	for n := range stored.Verifiers {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]VerifierResult, 0, len(names))
	for _, n := range names {
		v := stored.Verifiers[n]
		keys := make([]string, 0, len(v.Metadata))
		for k := range v.Metadata {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		md := make([]KeyValue, 0, len(keys))
		for _, k := range keys {
			md = append(md, KeyValue{Key: k, Value: v.Metadata[k]})
		}
		out = append(out, VerifierResult{
			Verifier: n, Success: v.Success, InfectedCount: v.InfectedCount, ScannedCount: v.ScannedCount,
			ScanTimeSeconds: v.ScanTimeSeconds, ScannedAt: v.ScannedAt, Metadata: md, Error: v.Error,
		})
	}
	return out
}
