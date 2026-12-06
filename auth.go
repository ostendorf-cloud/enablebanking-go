// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	// MaxTokenTTL is the longest token lifetime this client enforces. The vendor limit is not
	// verified against the live API.
	MaxTokenTTL = 24 * time.Hour

	// DefaultTokenTTL is the suggested lifetime for callers that have no preference.
	DefaultTokenTTL = time.Hour

	// minKeyBits is the shortest RSA key the signer accepts.
	minKeyBits = 2048

	// minTokenTTL is the shortest token lifetime the client accepts.
	minTokenTTL = time.Second

	jwtIssuer   = "enablebanking.com"
	jwtAudience = "api.enablebanking.com"
)

var (
	// ErrInvalidKey is returned when the PEM does not hold a usable RSA private key.
	ErrInvalidKey = errors.New("enablebanking: invalid private key")

	// ErrInvalidAppID is returned when the application id is empty.
	ErrInvalidAppID = errors.New("enablebanking: invalid application id")

	// ErrInvalidTTL is returned when a token lifetime is not between one second and MaxTokenTTL.
	ErrInvalidTTL = errors.New("enablebanking: token lifetime out of range")
)

// Signer creates the RS256 JWTs the API expects in the Authorization header.
//
// A Signer holds the private key in memory only. It never reads a path and never logs. It is
// safe for concurrent use.
type Signer struct {
	appID string
	key   *rsa.PrivateKey
	now   func() time.Time
}

// NewSigner returns a Signer for the application id and the PEM encoded RSA private key.
// PKCS#1 and PKCS#8 encodings are accepted.
func NewSigner(appID string, pemKey []byte) (*Signer, error) {
	if appID == "" {
		return nil, fmt.Errorf("%w: empty", ErrInvalidAppID)
	}

	key, err := parsePrivateKey(pemKey)
	if err != nil {
		return nil, err
	}

	return &Signer{appID: appID, key: key, now: time.Now}, nil
}

// NewSignerFromReader reads the PEM from r and returns a Signer.
func NewSignerFromReader(appID string, r io.Reader) (*Signer, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("enablebanking: read private key: %w", err)
	}

	return NewSigner(appID, data)
}

// Token returns a signed JWT that is valid for ttl, counted from now. The ttl must be at least
// one second and at most MaxTokenTTL.
func (s *Signer) Token(ttl time.Duration) (string, error) {
	if ttl < minTokenTTL || ttl > MaxTokenTTL {
		return "", fmt.Errorf("%w: %s", ErrInvalidTTL, ttl)
	}

	if s.key == nil {
		return "", fmt.Errorf("%w: signer has no key", ErrInvalidKey)
	}

	now := s.now
	if now == nil {
		now = time.Now
	}

	issued := now()

	header, err := json.Marshal(jwtHeader{Typ: "JWT", Alg: "RS256", Kid: s.appID})
	if err != nil {
		return "", fmt.Errorf("enablebanking: encode token header: %w", err)
	}

	claims, err := json.Marshal(jwtClaims{
		Iss: jwtIssuer,
		Aud: jwtAudience,
		Iat: issued.Unix(),
		Exp: issued.Add(ttl).Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("enablebanking: encode token claims: %w", err)
	}

	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)

	digest := sha256.Sum256([]byte(signingInput))

	signature, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("enablebanking: sign token: %w", err)
	}

	return signingInput + "." + enc.EncodeToString(signature), nil
}

type jwtHeader struct {
	Typ string `json:"typ"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type jwtClaims struct {
	Iss string `json:"iss"`
	Aud string `json:"aud"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
}

// parsePrivateKey decodes the first PEM block and returns its RSA key. Only the private key
// block types are accepted. Error text never carries key material.
func parsePrivateKey(pemKey []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemKey)
	if block == nil {
		return nil, fmt.Errorf("%w: no PEM block found", ErrInvalidKey)
	}

	if block.Type != "RSA PRIVATE KEY" && block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("%w: unexpected PEM block type", ErrInvalidKey)
	}

	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return checkKeySize(key)
	}

	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: not a PKCS#1 or PKCS#8 key", ErrInvalidKey)
	}

	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%w: key is not RSA", ErrInvalidKey)
	}

	return checkKeySize(key)
}

// checkKeySize rejects an RSA key shorter than minKeyBits.
func checkKeySize(key *rsa.PrivateKey) (*rsa.PrivateKey, error) {
	if key.N.BitLen() < minKeyBits {
		return nil, fmt.Errorf("%w: RSA key shorter than %d bits", ErrInvalidKey, minKeyBits)
	}

	return key, nil
}
