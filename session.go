// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// SessionStatus is the state of a session.
type SessionStatus string

// Session states the API documents. The API can add more, so compare against these and treat
// any other value as unknown.
const (
	SessionInvalid              SessionStatus = "INVALID"
	SessionPendingAuthorization SessionStatus = "PENDING_AUTHORIZATION"
	SessionReturnedFromBank     SessionStatus = "RETURNED_FROM_BANK"
	SessionAuthorized           SessionStatus = "AUTHORIZED"
	SessionExpired              SessionStatus = "EXPIRED"
	SessionClosed               SessionStatus = "CLOSED"
	SessionRevoked              SessionStatus = "REVOKED"
	SessionCancelled            SessionStatus = "CANCELLED" // spelling-ok: exported name and wire value of the API, a rename breaks consumers
)

// GenericIdentification is an account identifier that is not an IBAN. The field names follow
// the vendor schema and are not verified against it.
type GenericIdentification struct {
	Identification string `json:"identification"`
	SchemeName     string `json:"scheme_name"`
	Issuer         string `json:"issuer"`
}

// AccountIdentification identifies an account by IBAN or by another identifier. The IBAN is
// sensitive. The client never logs it and never puts it in an error.
type AccountIdentification struct {
	IBAN  string                 `json:"iban"`
	Other *GenericIdentification `json:"other"`
}

// AccountResource is an account of a session as the create session call returns it.
type AccountResource struct {
	// UID identifies the account in later calls. It is valid only while the session is
	// authorized and can be empty when the bank gives no access to the account.
	UID string `json:"uid"`

	AccountID     AccountIdentification   `json:"account_id"`
	AllAccountIDs []GenericIdentification `json:"all_account_ids"`
	Name          string                  `json:"name"`
	Details       string                  `json:"details"`

	// Currency is an ISO 4217 code.
	Currency string `json:"currency"`

	// CashAccountType is CACC, CASH, CARD, LOAN, SVGS or OTHR.
	CashAccountType string `json:"cash_account_type"`

	// Usage is PRIV or ORGA.
	Usage   string `json:"usage"`
	Product string `json:"product"`

	// IdentificationHash is derived from the account number. It matches the same account
	// across sessions. It is not valid as an account id in a path.
	IdentificationHash string `json:"identification_hash"`

	// Raw is the JSON of the account as the API sent it, for fields this type does not cover.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes the account and keeps its raw JSON.
func (a *AccountResource) UnmarshalJSON(data []byte) error {
	type plain AccountResource

	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}

	*a = AccountResource(p)
	// The decoder reuses data after the call, so keep a copy.
	a.Raw = append(json.RawMessage(nil), data...)

	return nil
}

// SessionAccount is an entry of accounts_data in the get session response.
type SessionAccount struct {
	UID                  string   `json:"uid"`
	IdentificationHash   string   `json:"identification_hash"`
	IdentificationHashes []string `json:"identification_hashes"`

	// Raw is the JSON of the entry as the API sent it.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes the entry and keeps its raw JSON.
func (a *SessionAccount) UnmarshalJSON(data []byte) error {
	type plain SessionAccount

	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}

	*a = SessionAccount(p)
	a.Raw = append(json.RawMessage(nil), data...)

	return nil
}

// Session is a user's authorization at a bank, as CreateSession and GetSession return it.
//
// The two calls fill different fields. CreateSession returns Accounts. GetSession returns
// AccountUIDs and AccountsData. Fields the API does not send stay zero.
type Session struct {
	// ID is the session id, sensitive like a credential. Keep it as secret as the code.
	ID string

	Status SessionStatus

	// Accounts holds the full accounts when the API sent objects, as CreateSession does.
	Accounts []AccountResource

	// AccountUIDs holds the account uids when the API sent plain strings in accounts, as
	// GetSession does.
	AccountUIDs []string

	// AccountsData is the accounts_data list of GetSession.
	AccountsData []SessionAccount

	ASPSP   ASPSPRef
	PSUType string

	// PSUIDHash is a hash of the PSU id of the authorization.
	PSUIDHash string

	// ValidUntil is the end of the consent (access.valid_until). After it the session expires
	// and the user has to authorize again. Store it to warn the user ahead of time. The zero
	// time means unknown: the API sent none or one the client cannot read. Raw has the
	// original. A time without an offset is read as UTC.
	ValidUntil time.Time

	// Authorized and Created follow the rules of ValidUntil: zero means unknown.
	Authorized time.Time
	Created    time.Time

	// Raw is the JSON the API sent, for fields this type does not cover.
	Raw json.RawMessage `json:"-"`
}

// sessionWire is the JSON shape of a session. The accounts are kept raw, because the create
// call sends objects and the get call sends strings.
type sessionWire struct {
	SessionID    string            `json:"session_id"`
	Status       SessionStatus     `json:"status"`
	Accounts     []json.RawMessage `json:"accounts"`
	AccountsData []SessionAccount  `json:"accounts_data"`
	ASPSP        ASPSPRef          `json:"aspsp"`
	PSUType      string            `json:"psu_type"`
	PSUIDHash    string            `json:"psu_id_hash"`
	Access       struct {
		ValidUntil string `json:"valid_until"`
	} `json:"access"`
	Authorized string `json:"authorized"`
	Created    string `json:"created"`
}

// UnmarshalJSON decodes a session and keeps its raw JSON. The errors name a field and never a
// value.
func (s *Session) UnmarshalJSON(data []byte) error {
	var w sessionWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}

	out := Session{
		ID:           w.SessionID,
		Status:       w.Status,
		AccountsData: w.AccountsData,
		ASPSP:        w.ASPSP,
		PSUType:      w.PSUType,
		PSUIDHash:    w.PSUIDHash,
		// The decoder reuses data after the call, so keep a copy.
		Raw: append(json.RawMessage(nil), data...),
	}

	for _, item := range w.Accounts {
		item = bytes.TrimSpace(item)
		if len(item) == 0 || item[0] == 'n' {
			continue
		}

		if item[0] == '"' {
			var uid string

			// The item is already valid JSON starting with a quote, so this cannot fail.
			_ = json.Unmarshal(item, &uid)

			out.AccountUIDs = append(out.AccountUIDs, uid)

			continue
		}

		var account AccountResource
		if err := json.Unmarshal(item, &account); err != nil {
			return fmt.Errorf("accounts entry: %w", err)
		}

		out.Accounts = append(out.Accounts, account)
	}

	out.ValidUntil = parseTime(w.Access.ValidUntil)
	out.Authorized = parseTime(w.Authorized)
	out.Created = parseTime(w.Created)

	*s = out

	return nil
}

// timeLayouts are the forms of a time the decoder accepts. Fractional seconds parse with each.
var timeLayouts = []string{
	time.RFC3339,               // 2027-01-02T03:04:05+02:00 and Z
	"2006-01-02T15:04:05Z0700", // 2027-01-02T03:04:05+0200
	"2006-01-02T15:04:05",      // no offset, read as UTC
}

// parseTime reads a time in one of timeLayouts. A time without an offset is UTC. An empty or
// unusable text gives the zero time, since a time the client cannot read must not fail a call
// after the bank created the session. Raw keeps the original text.
func parseTime(text string) time.Time {
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, text); err == nil {
			return t
		}
	}

	return time.Time{}
}

// CreateSession exchanges the code from the redirect for a session. The code is a secret and
// valid once. It never appears in an error or a log.
func (c *Client) CreateSession(ctx context.Context, code string) (*Session, error) {
	if code == "" {
		return nil, invalidField("code")
	}

	body := struct {
		Code string `json:"code"`
	}{Code: code}

	var out Session

	err := c.do(ctx, call{op: "create session", method: http.MethodPost, segments: []string{"sessions"}, body: body}, &out)
	if err != nil {
		return nil, err
	}

	// The code is spent by now. An answer without a session id is of no use, so say so.
	if out.ID == "" {
		return nil, fmt.Errorf("%w: create session: no session id", ErrInvalidResponse)
	}

	return &out, nil
}

// GetSession returns the session with the given id. The status tells whether it is still
// authorized. An expired or revoked session can come back as a Session with that status or as
// an error that matches ErrConsentExpired or ErrConsentRevoked.
//
// The vendor example of the response holds no session id, so ID is the requested id when the
// response has none. A response with neither a session id nor a status returns
// ErrInvalidResponse.
func (c *Client) GetSession(ctx context.Context, sessionID string) (*Session, error) {
	if sessionID == "" {
		return nil, invalidField("session id")
	}

	var out Session

	err := c.do(ctx, call{op: "get session", method: http.MethodGet, segments: []string{"sessions", sessionID}}, &out)
	if err != nil {
		return nil, err
	}

	if out.ID == "" {
		if out.Status == "" {
			return nil, fmt.Errorf("%w: get session: no session id or status", ErrInvalidResponse)
		}

		out.ID = sessionID
	}

	return &out, nil
}

// DeleteSession ends the session and closes the consent at the bank where possible.
func (c *Client) DeleteSession(ctx context.Context, sessionID string) error {
	return c.DeleteSessionWithPSU(ctx, sessionID, PSUHeaders{})
}

// DeleteSessionWithPSU calls DeleteSession with the current person's PSU headers.
func (c *Client) DeleteSessionWithPSU(ctx context.Context, sessionID string, psu PSUHeaders) error {
	if sessionID == "" {
		return invalidField("session id")
	}

	return c.do(ctx, call{psu: psu, op: "delete session", method: http.MethodDelete, segments: []string{"sessions", sessionID}}, nil)
}
