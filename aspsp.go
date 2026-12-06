// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// ErrInvalidCountry means the country filter is not an upper case ISO 3166 alpha 2 code. The
// client returns it before it sends a request.
var ErrInvalidCountry = errors.New("enablebanking: invalid country, want two upper case letters")

var countryPattern = regexp.MustCompile(`^[A-Z]{2}$`)

// ListASPSPsOptions filters ListASPSPs. An empty field leaves the filter out.
type ListASPSPsOptions struct {
	// Country is an ISO 3166 alpha 2 code in upper case, for example "DE".
	Country string

	// PSUType is "personal" or "business". The API validates it.
	PSUType string

	// Service is "AIS" or "PIS". The API validates it.
	Service string
}

// AuthMethod is one way a user can authenticate at an ASPSP.
type AuthMethod struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	PSUType string `json:"psu_type"`

	// Approach is REDIRECT, DECOUPLED or EMBEDDED.
	Approach string `json:"approach"`
	Hidden   bool   `json:"hidden_method"`
}

// ASPSP is a bank the API can connect to. It is decode only and has no MarshalJSON.
type ASPSP struct {
	Name        string
	Country     string
	BIC         string
	Logo        string
	PSUTypes    []string
	AuthMethods []AuthMethod

	// MaximumConsentValidity is the longest consent the bank allows. It is zero when the API
	// names none.
	MaximumConsentValidity time.Duration

	Beta               bool
	RequiredPSUHeaders []string

	// Raw is the JSON of the item as the API sent it, for fields this type does not cover.
	Raw json.RawMessage `json:"-"`
}

// aspspWire is the JSON shape of one item. The consent validity is a number of seconds.
type aspspWire struct {
	Name                   string          `json:"name"`
	Country                string          `json:"country"`
	BIC                    string          `json:"bic"`
	Logo                   string          `json:"logo"`
	PSUTypes               []string        `json:"psu_types"`
	AuthMethods            []AuthMethod    `json:"auth_methods"`
	MaximumConsentValidity json.RawMessage `json:"maximum_consent_validity"`
	Beta                   bool            `json:"beta"`
	RequiredPSUHeaders     []string        `json:"required_psu_headers"`
}

// UnmarshalJSON decodes one API item and keeps its raw JSON.
func (a *ASPSP) UnmarshalJSON(data []byte) error {
	var w aspspWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}

	validity, err := secondsToDuration(w.MaximumConsentValidity)
	if err != nil {
		// The error names the field and never the value.
		return fmt.Errorf("maximum_consent_validity is %w", err)
	}

	*a = ASPSP{
		Name:                   w.Name,
		Country:                w.Country,
		BIC:                    w.BIC,
		Logo:                   w.Logo,
		PSUTypes:               w.PSUTypes,
		AuthMethods:            w.AuthMethods,
		MaximumConsentValidity: validity,
		Beta:                   w.Beta,
		RequiredPSUHeaders:     w.RequiredPSUHeaders,
		// The decoder reuses data after the call, so keep a copy.
		Raw: append(json.RawMessage(nil), data...),
	}

	return nil
}

// secondsToDuration converts the API's number of seconds. A missing value gives zero. A
// fractional value and a number in a string are accepted, a negative or overflowing one is an
// error. The errors never carry the value.
func secondsToDuration(raw json.RawMessage) (time.Duration, error) {
	text := string(bytes.TrimSpace(raw))
	if text == "" || text == "null" {
		return 0, nil
	}

	if text[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, errors.New("not a number")
		}
	}

	// A JSON number starts with a digit or a minus sign. This also rules out the words
	// ParseFloat accepts, such as NaN and Inf.
	if text == "" || (text[0] != '-' && (text[0] < '0' || text[0] > '9')) || !json.Valid([]byte(text)) {
		return 0, errors.New("not a number")
	}

	seconds, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, errors.New("not a number")
	}

	if seconds < 0 || seconds > float64(math.MaxInt64/int64(time.Second)) {
		return 0, errors.New("out of range")
	}

	if whole, err := strconv.ParseInt(text, 10, 64); err == nil {
		return time.Duration(whole) * time.Second, nil
	}

	return time.Duration(seconds * float64(time.Second)), nil
}

// ListASPSPs returns the banks the API can connect to, optionally filtered.
func (c *Client) ListASPSPs(ctx context.Context, opts ListASPSPsOptions) ([]ASPSP, error) {
	if opts.Country != "" && !countryPattern.MatchString(opts.Country) {
		return nil, fmt.Errorf("%w: %w: country filter", ErrInvalidRequest, ErrInvalidCountry)
	}

	query := url.Values{}

	if opts.Country != "" {
		query.Set("country", opts.Country)
	}

	if opts.PSUType != "" {
		query.Set("psu_type", opts.PSUType)
	}

	if opts.Service != "" {
		query.Set("service", opts.Service)
	}

	var body json.RawMessage

	err := c.do(ctx, call{op: "list aspsps", method: http.MethodGet, segments: []string{"aspsps"}, query: query}, &body)
	if err != nil {
		return nil, err
	}

	items, err := aspspItems(body)
	if err != nil {
		return nil, fmt.Errorf("enablebanking: list aspsps: decode response: %w", err)
	}

	var out []ASPSP
	if err := json.Unmarshal(items, &out); err != nil {
		return nil, fmt.Errorf("enablebanking: list aspsps: decode response: %w", err)
	}

	return out, nil
}

// aspspItems returns the JSON array of ASPSPs in a response body.
//
// The shape of the response is not verified against the vendor spec, which says only that the
// response lists ASPSPs. Accept a top level array and an object with an "aspsps" array.
func aspspItems(body []byte) (json.RawMessage, error) {
	body = bytes.TrimSpace(body)

	switch {
	case len(body) == 0, bytes.Equal(body, []byte("null")):
		return json.RawMessage("[]"), nil
	case body[0] == '[':
		return body, nil
	}

	var wrapper struct {
		ASPSPs json.RawMessage `json:"aspsps"`
	}

	if err := json.Unmarshal(body, &wrapper); err != nil {
		return nil, err
	}

	if len(wrapper.ASPSPs) == 0 {
		return nil, errors.New("no aspsps array")
	}

	return wrapper.ASPSPs, nil
}
