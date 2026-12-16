package artifactrevision_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
)

func TestVerifierResultsReadsTheStoredShape(t *testing.T) {
	r := artifactrevision.Revision{VerificationResult: []byte(`{"verifiers":{"clamav":{"success":true,"scanned_count":3,"metadata":{"b":"2","a":"1"}},"antivirus":{"success":false,"infected_count":1}}}`)}
	got := r.VerifierResults()
	if len(got) != 2 || got[0].Verifier != "antivirus" || got[1].Verifier != "clamav" {
		t.Fatalf("VerifierResults() = %+v, want the verifiers by name", got)
	}
	if !got[1].Success || got[1].ScannedCount != 3 || len(got[1].Metadata) != 2 || got[1].Metadata[0].Key != "a" {
		t.Errorf("clamav = %+v", got[1])
	}
}

func TestVerifierResultsOfAnUnverifiedRevisionIsEmpty(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte(`not json`)} {
		got := artifactrevision.Revision{VerificationResult: raw}.VerifierResults()
		if got == nil || len(got) != 0 {
			t.Errorf("VerifierResults(%q) = %v, want an empty list", raw, got)
		}
	}
}
