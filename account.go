// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// AccountDetails describes one account. Every field is optional in the API. It is decode only
// and has no MarshalJSON.
//
// The API documents the response as AccountResource. The nested identification schemas are not
// fully documented, so the decoder is tolerant and keeps the whole object in Raw.
type AccountDetails struct {
	UID string

	// IBAN is account_id.iban. It is sensitive.
	IBAN string

	// OtherID is the identification string of a non IBAN account number. It is sensitive.
	OtherID string

	Name     string
	Currency string

	// CashAccountType is a vendor code such as CACC, CARD, CASH, LOAN, OTHR or SVGS.
	CashAccountType string

	// Usage is PRIV or ORGA.
	Usage string

	Product string
	Details string

	// ServicerName and ServicerBIC come from account_servicer.
	ServicerName string
	ServicerBIC  string

	CreditLimit *Amount

	// Raw is the JSON of the object as the API sent it, for fields this type does not cover.
	Raw json.RawMessage `json:"-"`
}

type accountWire struct {
	UID       string `json:"uid"`
	AccountID struct {
		IBAN  string          `json:"iban"`
		Other json.RawMessage `json:"other"`
	} `json:"account_id"`
	Name            string `json:"name"`
	Currency        string `json:"currency"`
	CashAccountType string `json:"cash_account_type"`
	Usage           string `json:"usage"`
	Product         string `json:"product"`
	Details         string `json:"details"`
	Servicer        struct {
		BICFI string `json:"bic_fi"`
		Name  string `json:"name"`
	} `json:"account_servicer"`
	CreditLimit *Amount `json:"credit_limit"`
}

// UnmarshalJSON decodes one account and keeps its raw JSON.
func (a *AccountDetails) UnmarshalJSON(data []byte) error {
	var w accountWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}

	*a = AccountDetails{
		UID:             w.UID,
		IBAN:            w.AccountID.IBAN,
		OtherID:         otherIdentification(w.AccountID.Other),
		Name:            w.Name,
		Currency:        w.Currency,
		CashAccountType: w.CashAccountType,
		Usage:           w.Usage,
		Product:         w.Product,
		Details:         w.Details,
		ServicerName:    w.Servicer.Name,
		ServicerBIC:     w.Servicer.BICFI,
		CreditLimit:     w.CreditLimit,
		Raw:             append(json.RawMessage(nil), data...),
	}

	return nil
}

// otherIdentification reads the identification of account_id.other. The schema is not
// documented, so it accepts an object with an "identification" string and a plain string. Any
// other shape gives an empty string.
func otherIdentification(raw json.RawMessage) string {
	if s, ok := rawString(raw); ok {
		return s
	}

	var obj struct {
		Identification json.RawMessage `json:"identification"`
	}

	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}

	s, _ := rawString(obj.Identification)

	return s
}

// rawString returns the value of a JSON string. It reports false for anything else.
func rawString(raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}

	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}

	return s, true
}

// GetAccountDetails returns the details of an account. The uid is the account uid from the
// session, not the identification hash.
func (c *Client) GetAccountDetails(ctx context.Context, accountUID string) (*AccountDetails, error) {
	if accountUID == "" {
		return nil, invalidField("account uid")
	}

	var body json.RawMessage

	err := c.do(ctx, call{op: "get account details", method: http.MethodGet, segments: []string{"accounts", accountUID, "details"}}, &body)
	if err != nil {
		return nil, err
	}

	// An empty body or null is a success status without an account.
	if trimmed := bytes.TrimSpace(body); len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("%w: get account details: no account", ErrInvalidResponse)
	}

	var out AccountDetails
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("enablebanking: get account details: decode response: %w", err)
	}

	return &out, nil
}
