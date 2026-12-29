// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DefaultRateLimitWait is the wait hint of a rate limit error when the response names none.
// Six hours is the default of this module. The vendor advice behind it is not verified.
const DefaultRateLimitWait = 6 * time.Hour

// Kinds of failure a caller branches on. Test them with errors.Is, never by string.
var (
	// ErrConsentExpired means the session expired. The user has to authorize again.
	ErrConsentExpired = errors.New("enablebanking: consent expired")

	// ErrConsentRevoked means the session was revoked or closed. The user has to authorize again.
	ErrConsentRevoked = errors.New("enablebanking: consent revoked or closed")

	// ErrRateLimited covers both bank and generic rate limits. The APIError
	// carries a wait hint in RetryAfter.
	ErrRateLimited = errors.New("enablebanking: rate limit exceeded")

	// ErrBankRateLimited identifies ASPSP_RATE_LIMIT_EXCEEDED. Check it before ErrRateLimited.
	ErrBankRateLimited = errors.New("enablebanking: bank rate limit exceeded")

	// ErrPSUHeaderNotProvided means the API reported a missing required PSU header.
	ErrPSUHeaderNotProvided = errors.New("enablebanking: missing PSU header")

	// ErrUnauthorized means the API did not accept the application credentials.
	ErrUnauthorized = errors.New("enablebanking: unauthorized")

	// ErrBankUnavailable means the bank did not answer or answered with an error.
	ErrBankUnavailable = errors.New("enablebanking: bank unavailable")
)

// Error codes of the API that map to a kind of failure.
const (
	codeExpiredSession        = "EXPIRED_SESSION"
	codeRevokedSession        = "REVOKED_SESSION"
	codeClosedSession         = "CLOSED_SESSION"
	codeMissingPSU            = "PSU_HEADER_NOT_PROVIDED"
	codeRateLimit             = "ASPSP_RATE_LIMIT_EXCEEDED"
	codeUnauthorizedAccess    = "UNAUTHORIZED_ACCESS"
	codeAuthorizationMissing  = "AUTHORIZATION_NOT_PROVIDED"
	codeUnauthorizedIP        = "UNAUTHORIZED_IP"
	codeAccessDenied          = "ACCESS_DENIED"
	codeBankError             = "ASPSP_ERROR"
	codeBankTimeout           = "ASPSP_TIMEOUT"
	codeBankAccountNotReached = "ASPSP_ACCOUNT_NOT_ACCESSIBLE"
)

// APIError is an error response of the API, or any non success response whose body is not one.
//
// It holds what the API said about the failure and never the request, a token or a response
// body. With PSU headers, Message, Detail and unrecognized codes stay empty.
// errors.Is matches it against the kinds above.
type APIError struct {
	// Op names the operation, for example "list aspsps".
	Op string

	// Status is the HTTP status.
	Status int

	// Code is the API's text error code, for example "ASPSP_RATE_LIMIT_EXCEEDED". It is empty
	// when the body was not an API error.
	Code string

	// Message and Detail are the API's own texts.
	Message string
	Detail  string

	// RetryAfter is a wait hint for ErrRateLimited. It comes from a Retry-After header, in seconds
	// or as an HTTP date, and is DefaultRateLimitWait when the response has none, a value that
	// cannot be read, or a date that is not in the future. It is zero for other failures.
	RetryAfter time.Duration
}

// codePattern is the shape of an API error code. Any other value stays out of the error text.
var codePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// Error implements error. The text carries the operation, status and code, never the message
// or the detail, since both can echo identifiers. The code appears only when it has the shape of
// an API error code. Without PSU headers Code keeps the raw value.
func (e *APIError) Error() string {
	text := fmt.Sprintf("enablebanking: %s: status %d", e.Op, e.Status)
	if codePattern.MatchString(e.Code) {
		text += " " + e.Code
	}

	return text
}

// Is reports whether target is the kind of failure e belongs to.
func (e *APIError) Is(target error) bool {
	if e == nil {
		return false
	}

	kind := e.kind()

	return kind != nil && (kind == target || (kind == ErrBankRateLimited && target == ErrRateLimited))
}

// kind maps the status and code to one of the sentinel errors, or nil.
func (e *APIError) kind() error {
	if kind := codeKind(e.Code); kind != nil {
		return kind
	}

	switch e.Status {
	case http.StatusTooManyRequests:
		return ErrRateLimited
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusRequestTimeout, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return ErrBankUnavailable
	}

	return nil
}

func codeKind(code string) error {
	switch code {
	case codeExpiredSession:
		return ErrConsentExpired
	case codeRevokedSession, codeClosedSession:
		return ErrConsentRevoked
	case codeRateLimit:
		return ErrBankRateLimited
	case codeMissingPSU:
		return ErrPSUHeaderNotProvided
	case codeUnauthorizedAccess, codeAuthorizationMissing, codeUnauthorizedIP, codeAccessDenied:
		return ErrUnauthorized
	case codeBankError, codeBankTimeout, codeBankAccountNotReached:
		return ErrBankUnavailable
	}

	return nil
}

// maxRetryAfter caps a Retry-After value, so the conversion to a duration cannot overflow.
const maxRetryAfter = 24 * time.Hour

// retryAfter reads a Retry-After header, given in seconds or as an HTTP date, relative to now. It
// returns false for a missing or unusable value, a negative number of seconds and a date that is
// not after now. The caller then uses DefaultRateLimitWait.
func retryAfter(value string, now time.Time) (time.Duration, bool) {
	seconds, err := strconv.Atoi(value)
	if err != nil {
		if errors.Is(err, strconv.ErrRange) && strings.TrimLeft(value, "0123456789") == "" {
			return maxRetryAfter, true
		}

		date, dateErr := http.ParseTime(value)
		if dateErr != nil {
			return 0, false
		}

		wait := date.Sub(now)
		if wait <= 0 {
			return 0, false
		}

		return min(wait, maxRetryAfter), true
	}

	if seconds < 0 {
		return 0, false
	}

	if seconds > int(maxRetryAfter/time.Second) {
		return maxRetryAfter, true
	}

	return time.Duration(seconds) * time.Second, true
}
