// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// BalanceType is the vendor code of a balance, for example "CLBD". Unknown codes pass through
// unchanged.
type BalanceType string

// The balance codes the API documents.
const (
	BalanceClosingAvailable       BalanceType = "CLAV"
	BalanceClosingBooked          BalanceType = "CLBD"
	BalanceForwardAvailable       BalanceType = "FWAV"
	BalanceInformation            BalanceType = "INFO"
	BalanceInterimAvailable       BalanceType = "ITAV"
	BalanceInterimBooked          BalanceType = "ITBD"
	BalanceOpeningAvailable       BalanceType = "OPAV"
	BalanceOpeningBooked          BalanceType = "OPBD"
	BalanceOther                  BalanceType = "OTHR"
	BalancePreviouslyClosedBooked BalanceType = "PRCD"
	BalanceValueDated             BalanceType = "VALU"
	BalanceExpected               BalanceType = "XPCD"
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

// Balance is one balance of an account. It is decode only and has no MarshalJSON.
type Balance struct {
	Name   string
	Amount Amount
	Type   BalanceType

	// CreditDebitIndicator is CRDT or DBIT when the bank sends it. The API does not document it
	// on a balance, so it is usually empty.
	CreditDebitIndicator string

	// ReferenceDate is the date the balance refers to, at midnight UTC. It is zero when absent or
	// unreadable.
	ReferenceDate time.Time

	// LastChangeDateTime is zero when absent or unreadable.
	LastChangeDateTime time.Time

	// Raw is the JSON of the object as the API sent it, for fields this type does not cover.
	Raw json.RawMessage `json:"-"`
}

type balanceWire struct {
	Name                 string          `json:"name"`
	Amount               Amount          `json:"balance_amount"`
	Type                 string          `json:"balance_type"`
	CreditDebitIndicator string          `json:"credit_debit_indicator"`
	ReferenceDate        json.RawMessage `json:"reference_date"`
	LastChangeDateTime   json.RawMessage `json:"last_change_date_time"`
}

// UnmarshalJSON decodes one balance and keeps its raw JSON. A date or time the decoder cannot
// read leaves the field zero.
func (b *Balance) UnmarshalJSON(data []byte) error {
	var w balanceWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}

	ref, _ := rawString(w.ReferenceDate)
	changed, _ := rawString(w.LastChangeDateTime)

	*b = Balance{
		Name:                 w.Name,
		Amount:               w.Amount,
		Type:                 BalanceType(w.Type),
		CreditDebitIndicator: w.CreditDebitIndicator,
		ReferenceDate:        parseBalanceDate(ref),
		LastChangeDateTime:   parseBalanceTime(changed),
		Raw:                  append(json.RawMessage(nil), data...),
	}

	return nil
}

// parseBalanceTime reads a date time. It accepts RFC 3339, an offset without a colon and no
// offset at all, which counts as UTC. An unreadable value gives the zero time.
func parseBalanceTime(s string) time.Time {
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02T15:04:05.999999999-0700",
		"2006-01-02T15:04:05.999999999",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}

	return time.Time{}
}

// parseBalanceDate reads a date. A full date time is accepted and kept as is. An unreadable
// value gives the zero time.
func parseBalanceDate(s string) time.Time {
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t
	}

	return parseBalanceTime(s)
}

// PickBalance returns the first balance whose type matches the types, trying the types in order
// of preference. It reports false when no balance matches or no type is given.
func PickBalance(bs []Balance, types ...BalanceType) (Balance, bool) {
	for _, want := range types {
		for _, b := range bs {
			if b.Type == want {
				return b, true
			}
		}
	}

	return Balance{}, false
}

// GetAccountDetails returns the details of an account. The uid is the account uid from the
// session, not the identification hash.
func (c *Client) GetAccountDetails(ctx context.Context, accountUID string) (*AccountDetails, error) {
	return c.GetAccountDetailsWithPSU(ctx, accountUID, PSUHeaders{})
}

// GetAccountDetailsWithPSU calls GetAccountDetails with the current person's PSU headers.
func (c *Client) GetAccountDetailsWithPSU(ctx context.Context, accountUID string, psu PSUHeaders) (*AccountDetails, error) {
	if accountUID == "" {
		return nil, invalidField("account uid")
	}

	var body json.RawMessage

	err := c.do(ctx, call{psu: psu, op: "get account details", method: http.MethodGet, segments: []string{"accounts", accountUID, "details"}}, &body)
	if err != nil {
		return nil, err
	}

	// An empty body or null is a success status without an account.
	if trimmed := bytes.TrimSpace(body); len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("%w: get account details: no account", ErrInvalidResponse)
	}

	var out AccountDetails
	if err := decodeJSON("get account details", body, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// GetBalances returns the balances of an account. The uid is the account uid from the session.
func (c *Client) GetBalances(ctx context.Context, accountUID string) ([]Balance, error) {
	return c.GetBalancesWithPSU(ctx, accountUID, PSUHeaders{})
}

// GetBalancesWithPSU calls GetBalances with the current person's PSU headers.
func (c *Client) GetBalancesWithPSU(ctx context.Context, accountUID string, psu PSUHeaders) ([]Balance, error) {
	if accountUID == "" {
		return nil, invalidField("account uid")
	}

	var body json.RawMessage

	err := c.do(ctx, call{psu: psu, op: "get balances", method: http.MethodGet, segments: []string{"accounts", accountUID, "balances"}}, &body)
	if err != nil {
		return nil, err
	}

	items, err := balanceItems(body)
	if err != nil {
		return nil, decodeError("get balances", err)
	}

	var elements []json.RawMessage
	if err := decodeJSON("get balances", items, &elements); err != nil {
		return nil, err
	}

	var out []Balance

	for _, element := range elements {
		// A null element is no balance. Skip it instead of yielding a zero Balance.
		if bytes.Equal(bytes.TrimSpace(element), []byte("null")) {
			continue
		}

		var b Balance
		if err := decodeJSON("get balances", element, &b); err != nil {
			return nil, err
		}

		out = append(out, b)
	}

	return out, nil
}

// balanceItems returns the JSON array of balances in a response body. The documented shape is an
// object with a "balances" array. A top level array is accepted too.
func balanceItems(body []byte) (json.RawMessage, error) {
	body = bytes.TrimSpace(body)

	switch {
	case len(body) == 0, bytes.Equal(body, []byte("null")):
		return json.RawMessage("[]"), nil
	case body[0] == '[':
		return body, nil
	}

	var wrapper struct {
		Balances json.RawMessage `json:"balances"`
	}

	if err := json.Unmarshal(body, &wrapper); err != nil {
		return nil, err
	}

	if len(wrapper.Balances) == 0 {
		return nil, errors.New("no balances array")
	}

	return wrapper.Balances, nil
}
