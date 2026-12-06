// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// ErrInvalidRequest means a request failed the checks the client runs before it sends anything.
// The error names the field and never its value. Test it with errors.Is.
var ErrInvalidRequest = errors.New("enablebanking: invalid request")

// ErrInvalidResponse means the API answered with a success status but without what the call
// needs, for example no session id. The error never carries a value. Test it with errors.Is.
var ErrInvalidResponse = errors.New("enablebanking: invalid response")

// invalidField returns ErrInvalidRequest naming the field. It never takes a value, since the
// values of a request can be secrets or identifiers.
func invalidField(field string) error {
	return fmt.Errorf("%w: %s", ErrInvalidRequest, field)
}

// validUntilLayout is RFC 3339 with a numeric offset, the format the API documents for
// access.valid_until. It prints +00:00 instead of Z for UTC.
const validUntilLayout = "2006-01-02T15:04:05.000000-07:00"

// Bool returns a pointer to v, for the optional access flags of StartAuthRequest.
func Bool(v bool) *bool { return &v }

// ASPSPRef names a bank in a request or a session. Name and Country are the values the API
// returns for the ASPSP in ListASPSPs.
type ASPSPRef struct {
	Name    string `json:"name"`
	Country string `json:"country"`
}

// StartAuthRequest starts the authorisation of a user at a bank.
type StartAuthRequest struct {
	// ASPSP is the bank. Name and Country are required, Country is two upper case letters.
	ASPSP ASPSPRef

	// State is returned unchanged as a query parameter when the bank redirects the user back.
	// It is required. Use an unguessable value and compare it on return. The behaviour is per the
	// vendor reference, not verified against the live API.
	State string

	// RedirectURL is where the bank sends the user back. It must be allowed for the
	// application. It is required.
	RedirectURL string

	// ValidUntil is the end of the consent. It is required, is sent with its UTC offset and
	// must not exceed now plus ASPSP.MaximumConsentValidity. The limit is per the vendor
	// reference, not verified against the live API.
	ValidUntil time.Time

	// PSUType is "personal" or "business". The API recommends it. The API validates it.
	PSUType string

	// AuthMethod is the name of one ASPSP.AuthMethods entry.
	AuthMethod string

	// Language is a two letter lower case code for the language of the bank pages.
	Language string

	// PSUID is an identifier of the user at the bank. The API generates a random one when it
	// is empty.
	PSUID string

	// Balances, Transactions and TransactionsExtendedHistory select the data the consent
	// covers. A nil pointer leaves the field out, so the API default applies, which is true.
	// Use Bool to set one.
	Balances                    *bool
	Transactions                *bool
	TransactionsExtendedHistory *bool
}

type startAuthAccess struct {
	ValidUntil                  string `json:"valid_until"`
	Balances                    *bool  `json:"balances,omitempty"`
	Transactions                *bool  `json:"transactions,omitempty"`
	TransactionsExtendedHistory *bool  `json:"transactions_extended_history,omitempty"`
}

type startAuthBody struct {
	Access      startAuthAccess `json:"access"`
	ASPSP       ASPSPRef        `json:"aspsp"`
	State       string          `json:"state"`
	RedirectURL string          `json:"redirect_url"`
	PSUType     string          `json:"psu_type,omitempty"`
	AuthMethod  string          `json:"auth_method,omitempty"`
	Language    string          `json:"language,omitempty"`
	PSUID       string          `json:"psu_id,omitempty"`
}

func (r StartAuthRequest) validate() error {
	switch {
	case r.ASPSP.Name == "":
		return invalidField("aspsp name")
	case r.ASPSP.Country == "":
		return invalidField("aspsp country")
	case !countryPattern.MatchString(r.ASPSP.Country):
		return fmt.Errorf("%w: %w: aspsp country", ErrInvalidRequest, ErrInvalidCountry)
	case r.State == "":
		return invalidField("state")
	case r.RedirectURL == "":
		return invalidField("redirect url")
	case r.ValidUntil.IsZero():
		return invalidField("valid until")
	}

	return nil
}

// StartAuthResponse is the answer to StartAuth.
type StartAuthResponse struct {
	// URL is where to send the user to authorise at the bank.
	URL string

	// AuthorizationID identifies the authorisation. It is not the session id.
	AuthorizationID string

	// PSUIDHash is a hash of the PSU id the authorisation used.
	PSUIDHash string

	// Raw is the JSON the API sent, for fields this type does not cover.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes the response and keeps its raw JSON.
func (r *StartAuthResponse) UnmarshalJSON(data []byte) error {
	var w struct {
		URL             string `json:"url"`
		AuthorizationID string `json:"authorization_id"`
		PSUIDHash       string `json:"psu_id_hash"`
	}

	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}

	*r = StartAuthResponse{
		URL:             w.URL,
		AuthorizationID: w.AuthorizationID,
		PSUIDHash:       w.PSUIDHash,
		// The decoder reuses data after the call, so keep a copy.
		Raw: append(json.RawMessage(nil), data...),
	}

	return nil
}

// StartAuth starts the authorisation of a user at a bank. The caller sends the user to the URL
// of the response and receives a code on the redirect URL, which CreateSession exchanges.
func (c *Client) StartAuth(ctx context.Context, req StartAuthRequest) (*StartAuthResponse, error) {
	if err := req.validate(); err != nil {
		return nil, err
	}

	body := startAuthBody{
		Access: startAuthAccess{
			ValidUntil:                  req.ValidUntil.Format(validUntilLayout),
			Balances:                    req.Balances,
			Transactions:                req.Transactions,
			TransactionsExtendedHistory: req.TransactionsExtendedHistory,
		},
		ASPSP:       req.ASPSP,
		State:       req.State,
		RedirectURL: req.RedirectURL,
		PSUType:     req.PSUType,
		AuthMethod:  req.AuthMethod,
		Language:    req.Language,
		PSUID:       req.PSUID,
	}

	var out StartAuthResponse

	err := c.do(ctx, call{op: "start auth", method: http.MethodPost, segments: []string{"auth"}, body: body}, &out)
	if err != nil {
		return nil, err
	}

	// An empty or null body decodes to nothing. Without a URL the user cannot be sent anywhere.
	if out.URL == "" {
		return nil, fmt.Errorf("%w: start auth: no url", ErrInvalidResponse)
	}

	return &out, nil
}
