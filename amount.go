// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

// Amount is a money value as the API sends it.
//
// Value holds the amount as text so callers can choose how to parse it.
// For Transaction.Amount only, the decoder also accepts a JSON number
// and preserves its exact spelling, including any sign and exponent.
type Amount struct {
	Currency string `json:"currency"`
	Value    string `json:"amount"`
}
