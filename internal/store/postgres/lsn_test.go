package postgres_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/store/postgres"
)

func TestLSNRoundTrip(t *testing.T) {
	tests := []struct {
		text string
		want postgres.LSN
	}{
		{"0/0", 0},
		{"0/16B3748", 0x16B3748},
		{"1/0", 1 << 32},
		{"A/FF", 10<<32 | 0xFF},
		{"FFFFFFFF/FFFFFFFF", postgres.LSN(^uint64(0))},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			got, err := postgres.ParseLSN(tt.text)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("ParseLSN() = %d, want %d", got, tt.want)
			}
			if s := got.String(); s != tt.text {
				t.Errorf("String() = %q, want %q", s, tt.text)
			}
		})
	}
}

func TestParseLSNErrors(t *testing.T) {
	for _, s := range []string{"", "16B3748", "G/0", "0/G", "100000000/0", "0/100000000"} {
		if _, err := postgres.ParseLSN(s); err == nil {
			t.Errorf("ParseLSN(%q) error = nil, want an error", s)
		}
	}
}
