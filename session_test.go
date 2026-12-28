// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testCode      = "code-secret-value"
	testSessionID = "5b0c1f7e-0000-4000-8000-session-secret"
	testIBAN      = "FI2112345600000785"
)

const createResponse = `{"session_id":"` + testSessionID + `","accounts":[{"account_id":{"iban":"` + testIBAN + `"},` +
	`"all_account_ids":[{"identification":"123","scheme_name":"BBAN"}],"name":"Main","currency":"EUR",` +
	`"cash_account_type":"CACC","usage":"PRIV","product":"Gold","details":"d","uid":"uid-1",` +
	`"identification_hash":"h1","extra":1},{"account_id":{"other":{"identification":"X9"}},"currency":"SEK"}],` +
	`"aspsp":{"name":"Mock ASPSP","country":"FI"},"psu_type":"personal","access":{"valid_until":"2027-01-02T03:04:05.000000+02:00"}}`

const getResponse = `{"status":"AUTHORIZED","accounts":["uid-1","uid-2"],` +
	`"accounts_data":[{"uid":"uid-1","identification_hash":"h1","identification_hashes":["h1","h1b"]},` +
	`{"uid":"uid-2","identification_hash":"h2"}],"aspsp":{"name":"Mock ASPSP","country":"FI"},"psu_type":"business",` +
	`"psu_id_hash":"ph","access":{"valid_until":"2027-01-02T03:04:05+00:00"},` +
	`"authorized":"2026-12-01T10:00:00Z","created":"2026-12-01T09:59:00.123456+01:00"}`

func TestCreateSession(t *testing.T) {
	t.Parallel()

	var gotPath, gotMethod string

	var gotBody map[string]any

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkPSU(t, r, nil)
		gotPath, gotMethod = r.URL.Path, r.Method

		_ = json.NewDecoder(r.Body).Decode(&gotBody)

		_, _ = w.Write([]byte(createResponse))
	}))

	got, err := c.CreateSession(context.Background(), testCode)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	if gotPath != "/sessions" || gotMethod != http.MethodPost {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}

	if len(gotBody) != 1 || gotBody["code"] != testCode {
		t.Errorf("body = %v, want only the code", gotBody)
	}

	if got.ID != testSessionID || got.PSUType != "personal" || got.ASPSP != (ASPSPRef{Name: "Mock ASPSP", Country: "FI"}) {
		t.Errorf("session = %+v", got)
	}

	wantValid := time.Date(2027, 1, 2, 1, 4, 5, 0, time.UTC)
	if !got.ValidUntil.Equal(wantValid) {
		t.Errorf("ValidUntil = %s, want %s", got.ValidUntil, wantValid)
	}

	if _, offset := got.ValidUntil.Zone(); offset != 2*3600 {
		t.Errorf("offset = %d, want 7200", offset)
	}

	if len(got.Accounts) != 2 || len(got.AccountUIDs) != 0 {
		t.Fatalf("accounts = %d, uids = %d", len(got.Accounts), len(got.AccountUIDs))
	}

	first := got.Accounts[0]
	if len(first.Raw) == 0 {
		t.Error("account raw is empty")
	}

	first.Raw = nil

	want := AccountResource{
		UID:                "uid-1",
		AccountID:          AccountIdentification{IBAN: testIBAN},
		AllAccountIDs:      []GenericIdentification{{Identification: "123", SchemeName: "BBAN"}},
		Name:               "Main",
		Details:            "d",
		Currency:           "EUR",
		CashAccountType:    "CACC",
		Usage:              "PRIV",
		Product:            "Gold",
		IdentificationHash: "h1",
	}

	if !reflect.DeepEqual(first, want) {
		t.Errorf("account = %+v, want %+v", first, want)
	}

	second := got.Accounts[1]
	if second.AccountID.Other == nil || second.AccountID.Other.Identification != "X9" || second.AccountID.IBAN != "" {
		t.Errorf("other identification = %+v", second.AccountID)
	}

	if string(got.Raw) != createResponse {
		t.Errorf("raw = %s", got.Raw)
	}
}

func TestCreateSessionKeepsRawPerAccount(t *testing.T) {
	t.Parallel()

	const first, second = `{"uid":"a","extra":1}`, `{"uid":"b","extra":2}`

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"session_id":"s","accounts":[` + first + `,` + second + `]}`))
	}))

	got, err := c.CreateSession(context.Background(), testCode)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	if len(got.Accounts) != 2 || string(got.Accounts[0].Raw) != first || string(got.Accounts[1].Raw) != second {
		t.Errorf("accounts = %+v", got.Accounts)
	}

	if !got.ValidUntil.IsZero() || !got.Authorized.IsZero() || !got.Created.IsZero() {
		t.Errorf("times = %v %v %v, want zero", got.ValidUntil, got.Authorized, got.Created)
	}
}

func TestGetSessionShapes(t *testing.T) {
	t.Parallel()

	var gotPath, gotMethod string

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkPSU(t, r, nil)
		gotPath, gotMethod = r.URL.Path, r.Method

		_, _ = w.Write([]byte(getResponse))
	}))

	got, err := c.GetSession(context.Background(), testSessionID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}

	if gotPath != "/sessions/"+testSessionID || gotMethod != http.MethodGet {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}

	if got.Status != SessionAuthorized || got.PSUType != "business" || got.PSUIDHash != "ph" {
		t.Errorf("session = %+v", got)
	}

	if !reflect.DeepEqual(got.AccountUIDs, []string{"uid-1", "uid-2"}) || len(got.Accounts) != 0 {
		t.Errorf("uids = %v, accounts = %v", got.AccountUIDs, got.Accounts)
	}

	if len(got.AccountsData) != 2 {
		t.Fatalf("accounts data = %+v", got.AccountsData)
	}

	if d := got.AccountsData[0]; d.UID != "uid-1" || d.IdentificationHash != "h1" ||
		!reflect.DeepEqual(d.IdentificationHashes, []string{"h1", "h1b"}) || len(d.Raw) == 0 {
		t.Errorf("accounts data[0] = %+v", d)
	}

	if !got.ValidUntil.Equal(time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("ValidUntil = %s", got.ValidUntil)
	}

	if !got.Authorized.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("Authorized = %s", got.Authorized)
	}

	if want := time.Date(2026, 12, 1, 8, 59, 0, 123456000, time.UTC); !got.Created.Equal(want) {
		t.Errorf("Created = %s, want %s", got.Created, want)
	}

	if string(got.Raw) != getResponse {
		t.Errorf("raw = %s", got.Raw)
	}
}

func TestGetSessionEscapesID(t *testing.T) {
	t.Parallel()

	var gotPath string

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()

		_, _ = w.Write([]byte(`{"status":"AUTHORIZED"}`))
	}))

	if _, err := c.GetSession(context.Background(), "a b%"); err != nil {
		t.Fatalf("GetSession: %v", err)
	}

	if gotPath != "/sessions/a%20b%25" {
		t.Errorf("path = %s", gotPath)
	}
}

func TestSessionStatuses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status SessionStatus
		want   string
	}{
		{SessionInvalid, "INVALID"},
		{SessionPendingAuthorization, "PENDING_AUTHORIZATION"},
		{SessionReturnedFromBank, "RETURNED_FROM_BANK"},
		{SessionAuthorized, "AUTHORIZED"},
		{SessionExpired, "EXPIRED"},
		{SessionClosed, "CLOSED"},
		{SessionRevoked, "REVOKED"},
		{SessionCancelled, "CANCELLED"}, // spelling-ok: wire value of the API
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"status":"` + tt.want + `"}`))
			}))

			got, err := c.GetSession(context.Background(), "id")
			if err != nil {
				t.Fatalf("GetSession: %v", err)
			}

			if got.Status != tt.status || string(got.Status) != tt.want {
				t.Errorf("status = %q, want %q", got.Status, tt.want)
			}
		})
	}
}

func TestSessionDecodeErrorsCarryNoValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
	}{
		{name: "account of wrong type", body: `{"accounts":[5]}`},
		{name: "status of wrong type", body: `{"status":{"k":"secret-time"}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))

			_, err := c.GetSession(context.Background(), "id")
			if err == nil {
				t.Fatal("want an error")
			}

			if strings.Contains(err.Error(), "secret-time") {
				t.Errorf("error carries a value: %v", err)
			}
		})
	}
}

func TestSessionTimeForms(t *testing.T) {
	t.Parallel()

	utc := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

	tests := []struct {
		name string
		text string
		want time.Time
	}{
		{name: "offset", text: "2027-01-02T05:04:05+02:00", want: utc},
		{name: "zulu", text: "2027-01-02T03:04:05Z", want: utc},
		{name: "fraction and offset", text: "2027-01-02T03:04:05.000000+00:00", want: utc},
		{name: "no offset", text: "2027-01-02T03:04:05", want: utc},
		{name: "no offset with fraction", text: "2027-01-02T03:04:05.5", want: utc.Add(500 * time.Millisecond)},
		{name: "compact offset", text: "2027-01-02T05:04:05+0200", want: utc},
		{name: "compact zero offset", text: "2027-01-02T03:04:05+0000", want: utc},
		{name: "unreadable", text: "secret-time", want: time.Time{}},
		{name: "date only", text: "2027-01-02", want: time.Time{}},
		{name: "empty", text: "", want: time.Time{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"status":"AUTHORIZED","access":{"valid_until":"` + tt.text + `"},` +
					`"authorized":"` + tt.text + `","created":"` + tt.text + `"}`))
			}))

			got, err := c.GetSession(context.Background(), "id")
			if err != nil {
				t.Fatalf("GetSession: %v", err)
			}

			for name, v := range map[string]time.Time{"valid until": got.ValidUntil, "authorized": got.Authorized, "created": got.Created} {
				if !v.Equal(tt.want) {
					t.Errorf("%s = %s, want %s", name, v, tt.want)
				}
			}

			if !strings.Contains(string(got.Raw), tt.text) {
				t.Errorf("raw lost the original time: %s", got.Raw)
			}
		})
	}
}

func TestSessionIncompleteResponse(t *testing.T) {
	t.Parallel()

	bodies := map[string]string{"empty body": ``, "null": `null`, "empty object": `{}`}

	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(body))
			}))

			got, err := c.CreateSession(context.Background(), testCode)
			if !errors.Is(err, ErrInvalidResponse) || got != nil {
				t.Errorf("create: got %+v, error %v, want ErrInvalidResponse", got, err)
			}

			if err != nil && strings.Contains(err.Error(), testCode) {
				t.Errorf("create: error carries the code: %v", err)
			}

			got, err = c.GetSession(context.Background(), testSessionID)
			if !errors.Is(err, ErrInvalidResponse) || got != nil {
				t.Errorf("get: got %+v, error %v, want ErrInvalidResponse", got, err)
			}

			if err != nil && strings.Contains(err.Error(), testSessionID) {
				t.Errorf("get: error carries the session id: %v", err)
			}
		})
	}
}

func TestGetSessionIDFromRequest(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(getResponse))
	}))

	got, err := c.GetSession(context.Background(), testSessionID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}

	if got.ID != testSessionID {
		t.Errorf("ID = %q, want the requested id", got.ID)
	}
}

func TestSessionCallValidation(t *testing.T) {
	t.Parallel()

	calls := map[string]func(*Client, string) error{
		"create": func(c *Client, v string) error { _, err := c.CreateSession(context.Background(), v); return err },
		"get":    func(c *Client, v string) error { _, err := c.GetSession(context.Background(), v); return err },
		"delete": func(c *Client, v string) error { return c.DeleteSession(context.Background(), v) },
	}

	for name, fn := range calls {
		t.Run(name+" empty", func(t *testing.T) {
			t.Parallel()

			var requests atomic.Int32

			c, tokens := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				requests.Add(1)
			}))

			if err := fn(c, ""); !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("error = %v, want ErrInvalidRequest", err)
			}

			if requests.Load() != 0 || tokens.calls.Load() != 0 {
				t.Errorf("%d requests, %d tokens, want none", requests.Load(), tokens.calls.Load())
			}
		})
	}
}

func TestSessionErrorsCarryNoValues(t *testing.T) {
	t.Parallel()

	const echo = `{"code":404,"error":"SESSION_DOES_NOT_EXIST","message":"` + testSessionID + " " + testCode + " " + testIBAN + `","detail":"` + testCode + `"}`

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(echo))
	}))

	_, createErr := c.CreateSession(context.Background(), testCode)
	_, getErr := c.GetSession(context.Background(), testSessionID)
	deleteErr := c.DeleteSession(context.Background(), testSessionID)

	for name, err := range map[string]error{"create": createErr, "get": getErr, "delete": deleteErr} {
		if err == nil {
			t.Fatalf("%s: want an error", name)
		}

		for _, secret := range []string{testCode, testSessionID, testIBAN} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: error carries a value: %v", name, err)
			}
		}
	}
}

func TestSessionAPIErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"code":401,"error":"UNAUTHORIZED_ACCESS"}`, want: ErrUnauthorized},
		{name: "unauthorized without body", status: http.StatusUnauthorized, body: ``, want: ErrUnauthorized},
		{name: "expired session", status: http.StatusForbidden, body: `{"code":403,"error":"EXPIRED_SESSION"}`, want: ErrConsentExpired},
		{name: "revoked session", status: http.StatusForbidden, body: `{"code":403,"error":"REVOKED_SESSION"}`, want: ErrConsentRevoked},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))

			if _, err := c.CreateSession(context.Background(), testCode); !errors.Is(err, tt.want) {
				t.Errorf("create: error = %v, want %v", err, tt.want)
			}

			if _, err := c.GetSession(context.Background(), "id"); !errors.Is(err, tt.want) {
				t.Errorf("get: error = %v, want %v", err, tt.want)
			}

			if err := c.DeleteSession(context.Background(), "id"); !errors.Is(err, tt.want) {
				t.Errorf("delete: error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestDeleteSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "message body", status: http.StatusOK, body: `{"message":"OK"}`},
		{name: "empty 204", status: http.StatusNoContent, body: ``},
		{name: "empty 200", status: http.StatusOK, body: ``},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gotPath, gotMethod string

			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotMethod = r.URL.Path, r.Method

				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))

			if err := c.DeleteSession(context.Background(), testSessionID); err != nil {
				t.Fatalf("DeleteSession: %v", err)
			}

			if gotPath != "/sessions/"+testSessionID || gotMethod != http.MethodDelete {
				t.Errorf("request = %s %s", gotMethod, gotPath)
			}
		})
	}
}

func TestSessionCanceledContext(t *testing.T) {
	t.Parallel()

	c, _ := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request must not be sent")
	}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := c.CreateSession(ctx, testCode); !errors.Is(err, context.Canceled) {
		t.Errorf("create: error = %v, want context.Canceled", err)
	}

	if _, err := c.GetSession(ctx, "id"); !errors.Is(err, context.Canceled) {
		t.Errorf("get: error = %v, want context.Canceled", err)
	}

	if err := c.DeleteSession(ctx, "id"); !errors.Is(err, context.Canceled) {
		t.Errorf("delete: error = %v, want context.Canceled", err)
	}
}

func TestDeleteSessionPSU(t *testing.T) {
	t.Parallel()
	for _, tc := range psuCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkPSU(t, r, tc.want)
				if r.Method != http.MethodDelete || r.URL.Path != "/sessions/s" {
					t.Error("unexpected session request")
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			var err error
			if tc.psu == nil {
				err = c.DeleteSession(context.Background(), "s")
			} else {
				err = c.DeleteSessionWithPSU(context.Background(), "s", *tc.psu)
			}
			if err != nil {
				t.Error("delete failed")
			}
		})
	}
}
