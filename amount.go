// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

// Amount is a money value as the API sends it.
//
// Value is the decimal string from the API, for example "-12.50", with a dot as
// the separator. It stays a string so no precision is lost. Callers parse it
// with a decimal type of their choice.
type Amount struct {
	Currency string `json:"currency"`
	Value    string `json:"amount"`
}
