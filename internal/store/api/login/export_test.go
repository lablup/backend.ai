package loginstore

import "github.com/lablup/backend.ai/internal/domain/login"

// ResultOf is resultOf for the tests.
func ResultOf(refused, v login.TOTPVerdict, err error) (login.TOTPVerdict, error) {
	return resultOf(refused, v, err)
}

// Refusal is the error a writer refuses with, for the tests.
func Refusal(verdict login.TOTPVerdict) error { return refusal{verdict: verdict} }
