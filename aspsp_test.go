// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const aspspItem = `{"name":"Mock ASPSP","country":"FI","bic":"MOCKFI22","logo":"https://example.com/logo.png",` +
	`"psu_types":["personal","business"],"maximum_consent_validity":15552000,"beta":true,` +
	`"required_psu_headers":["Psu-Ip-Address"],` +
	`"auth_methods":[{"name":"redirect","title":"Redirect","psu_type":"personal","approach":"REDIRECT","hidden_method":true}],` +
	`"group":{"name":"Mock"}}`

func TestListASPSPsQuery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		opts ListASPSPsOptions
		want url.Values
	}{
		{name: "no filters", opts: ListASPSPsOptions{}, want: url.Values{}},
		{
			name: "all filters",
			opts: ListASPSPsOptions{Country: "DE", PSUType: "personal", Service: "AIS"},
			want: url.Values{"country": {"DE"}, "psu_type": {"personal"}, "service": {"AIS"}},
		},
		{name: "country only", opts: ListASPSPsOptions{Country: "FI"}, want: url.Values{"country": {"FI"}}},
		{name: "service only", opts: ListASPSPsOptions{Service: "PIS"}, want: url.Values{"service": {"PIS"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gotPath, gotMethod string

			var gotQuery url.Values

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotMethod, gotQuery = r.URL.Path, r.Method, r.URL.Query()

				_, _ = w.Write([]byte(`[]`))
			}))

			if _, err := c.ListASPSPs(context.Background(), tt.opts); err != nil {
				t.Fatalf("ListASPSPs: %v", err)
			}

			if gotPath != "/aspsps" || gotMethod != http.MethodGet {
				t.Errorf("request = %s %s", gotMethod, gotPath)
			}

			if !reflect.DeepEqual(gotQuery, tt.want) {
				t.Errorf("query = %v, want %v", gotQuery, tt.want)
			}
		})
	}
}

func TestListASPSPsResponseShapes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		body    string
		want    int
		wantErr bool
	}{
		{name: "top level array", body: `[` + aspspItem + `,` + aspspItem + `]`, want: 2},
		{name: "wrapped in aspsps", body: `{"aspsps":[` + aspspItem + `]}`, want: 1},
		{name: "empty array", body: `[]`, want: 0},
		{name: "empty wrapped array", body: `{"aspsps":[]}`, want: 0},
		{name: "blank body", body: ` `, want: 0},
		{name: "null", body: `null`, want: 0},
		{name: "object without aspsps", body: `{"banks":[]}`, wantErr: true},
		{name: "item of wrong type", body: `[{"name":5}]`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))

			got, err := c.ListASPSPs(context.Background(), ListASPSPsOptions{})
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}

			if len(got) != tt.want {
				t.Fatalf("got %d items, want %d", len(got), tt.want)
			}
		})
	}
}

func TestListASPSPsDecodesFields(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[` + aspspItem + `]`))
	}))

	got, err := c.ListASPSPs(context.Background(), ListASPSPsOptions{})
	if err != nil {
		t.Fatalf("ListASPSPs: %v", err)
	}

	want := ASPSP{
		Name:                   "Mock ASPSP",
		Country:                "FI",
		BIC:                    "MOCKFI22",
		Logo:                   "https://example.com/logo.png",
		PSUTypes:               []string{"personal", "business"},
		MaximumConsentValidity: 180 * 24 * time.Hour,
		Beta:                   true,
		RequiredPSUHeaders:     []string{"Psu-Ip-Address"},
		AuthMethods: []AuthMethod{
			{Name: "redirect", Title: "Redirect", PSUType: "personal", Approach: "REDIRECT", Hidden: true},
		},
	}

	if len(got) != 1 {
		t.Fatalf("got %d items", len(got))
	}

	if string(got[0].Raw) != aspspItem {
		t.Errorf("raw = %s", got[0].Raw)
	}

	got[0].Raw = nil

	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("got %+v, want %+v", got[0], want)
	}
}

func TestListASPSPsKeepsRawPerItem(t *testing.T) {
	t.Parallel()

	const first, second = `{"name":"A","extra":1}`, `{"name":"B","extra":2}`

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"aspsps":[` + first + `,` + second + `]}`))
	}))

	got, err := c.ListASPSPs(context.Background(), ListASPSPsOptions{})
	if err != nil {
		t.Fatalf("ListASPSPs: %v", err)
	}

	if len(got) != 2 || string(got[0].Raw) != first || string(got[1].Raw) != second {
		t.Errorf("raw = %v", got)
	}
}

func TestListASPSPsConsentValidity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		field   string
		want    time.Duration
		wantErr bool
		leak    string
	}{
		{name: "missing", field: ``, want: 0},
		{name: "null", field: `,"maximum_consent_validity":null`, want: 0},
		{name: "zero", field: `,"maximum_consent_validity":0`, want: 0},
		{name: "one day", field: `,"maximum_consent_validity":86400`, want: 24 * time.Hour},
		{name: "180 days", field: `,"maximum_consent_validity":15552000`, want: 180 * 24 * time.Hour},
		{name: "integral float", field: `,"maximum_consent_validity":86400.0`, want: 24 * time.Hour},
		{name: "quoted number", field: `,"maximum_consent_validity":"86400"`, want: 24 * time.Hour},
		{name: "fraction", field: `,"maximum_consent_validity":1.5`, want: 1500 * time.Millisecond},
		{name: "exponent", field: `,"maximum_consent_validity":1e3`, want: 1000 * time.Second},
		{name: "maximum", field: `,"maximum_consent_validity":9223372036`, want: 9223372036 * time.Second},
		{name: "negative", field: `,"maximum_consent_validity":-1234`, wantErr: true, leak: "1234"},
		{name: "overflow", field: `,"maximum_consent_validity":9999999999999`, wantErr: true, leak: "9999999999999"},
		{name: "exponent overflow", field: `,"maximum_consent_validity":1e400`, wantErr: true, leak: "1e400"},
		{name: "not a number", field: `,"maximum_consent_validity":"secret-value"`, wantErr: true, leak: "secret-value"},
		{name: "quoted NaN", field: `,"maximum_consent_validity":"NaN"`, wantErr: true, leak: "NaN"},
		{name: "boolean", field: `,"maximum_consent_validity":true`, wantErr: true, leak: "true"},
		{name: "object", field: `,"maximum_consent_validity":{"k":"secret-value"}`, wantErr: true, leak: "secret-value"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`[{"name":"A","country":"DE"` + tt.field + `}]`))
			}))

			got, err := c.ListASPSPs(context.Background(), ListASPSPsOptions{})
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}

			if err != nil && strings.Contains(err.Error(), tt.leak) {
				t.Errorf("error carries the value %q: %v", tt.leak, err)
			}

			if err == nil && got[0].MaximumConsentValidity != tt.want {
				t.Errorf("validity = %s, want %s", got[0].MaximumConsentValidity, tt.want)
			}
		})
	}
}

func TestListASPSPsInvalidCountry(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32

	c, tokens := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))

	for _, country := range []string{"de", "D", "DEU", "D1", " DE", "DE\n", "Ä"} {
		t.Run(country, func(t *testing.T) {
			_, err := c.ListASPSPs(context.Background(), ListASPSPsOptions{Country: country})
			if !errors.Is(err, ErrInvalidCountry) {
				t.Fatalf("error = %v, want ErrInvalidCountry", err)
			}

			if !errors.Is(err, ErrInvalidRequest) {
				t.Errorf("error = %v, want ErrInvalidRequest too", err)
			}
		})
	}

	if got := requests.Load(); got != 0 {
		t.Errorf("%d requests sent, want none", got)
	}

	if got := tokens.calls.Load(); got != 0 {
		t.Errorf("%d tokens created, want none", got)
	}
}

func TestListASPSPsAPIError(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"error":"UNAUTHORIZED_ACCESS","message":"no"}`))
	}))

	_, err := c.ListASPSPs(context.Background(), ListASPSPsOptions{})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("error = %v, want ErrUnauthorized", err)
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusUnauthorized {
		t.Errorf("error = %v, want *APIError with status 401", err)
	}
}

func TestListASPSPsCancelledContext(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request must not be sent")
	}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := c.ListASPSPs(ctx, ListASPSPsOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
