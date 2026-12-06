// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Apache-2.0

package enablebanking

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"
)

// newTestKey returns a throwaway key. No real credential is ever used in a test.
func newTestKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	return key
}

func pkcs1PEM(key *rsa.PrivateKey) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

func pkcs8PEM(t *testing.T, key any) []byte {
	t.Helper()

	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal pkcs8: %v", err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func TestNewSigner(t *testing.T) {
	t.Parallel()

	rsaKey := newTestKey(t)

	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ec key: %v", err)
	}

	shortKey, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate short key: %v", err)
	}

	garbage := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("x")})

	wrongType := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: x509.MarshalPKCS1PrivateKey(rsaKey)})

	tests := []struct {
		name         string
		appID        string
		pem          []byte
		wantErr      bool
		wantKeyErr   bool
		wantAppIDErr bool
	}{
		{name: "pkcs1", appID: "app", pem: pkcs1PEM(rsaKey)},
		{name: "pkcs8", appID: "app", pem: pkcs8PEM(t, rsaKey)},
		{name: "no pem", appID: "app", pem: []byte("not a pem"), wantErr: true, wantKeyErr: true},
		{name: "garbage block", appID: "app", pem: garbage, wantErr: true, wantKeyErr: true},
		{name: "ec key", appID: "app", pem: pkcs8PEM(t, ecKey), wantErr: true, wantKeyErr: true},
		{name: "wrong block type", appID: "app", pem: wrongType, wantErr: true, wantKeyErr: true},
		{name: "short pkcs1 key", appID: "app", pem: pkcs1PEM(shortKey), wantErr: true, wantKeyErr: true},
		{name: "short pkcs8 key", appID: "app", pem: pkcs8PEM(t, shortKey), wantErr: true, wantKeyErr: true},
		{name: "empty app id", appID: "", pem: pkcs1PEM(rsaKey), wantErr: true, wantAppIDErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := NewSigner(tt.appID, tt.pem)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %t", err, tt.wantErr)
			}

			if tt.wantKeyErr && !errors.Is(err, ErrInvalidKey) {
				t.Fatalf("error = %v, want ErrInvalidKey", err)
			}

			if tt.wantAppIDErr && !errors.Is(err, ErrInvalidAppID) {
				t.Fatalf("error = %v, want ErrInvalidAppID", err)
			}
		})
	}
}

func TestNewSignerFromReader(t *testing.T) {
	t.Parallel()

	key := newTestKey(t)

	if _, err := NewSignerFromReader("app", strings.NewReader(string(pkcs1PEM(key)))); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := NewSignerFromReader("app", strings.NewReader("nope")); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("error = %v, want ErrInvalidKey", err)
	}
}

func TestSignerToken(t *testing.T) {
	t.Parallel()

	key := newTestKey(t)

	signer, err := NewSigner("my-app-id", pkcs1PEM(key))
	if err != nil {
		t.Fatalf("new signer: %v", err)
	}

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	signer.now = func() time.Time { return now }

	token, err := signer.Token(time.Hour)
	if err != nil {
		t.Fatalf("token: %v", err)
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d parts, want 3", len(parts))
	}

	var header jwtHeader
	decodePart(t, parts[0], &header)

	if want := (jwtHeader{Typ: "JWT", Alg: "RS256", Kid: "my-app-id"}); header != want {
		t.Errorf("header = %+v, want %+v", header, want)
	}

	var claims jwtClaims
	decodePart(t, parts[1], &claims)

	want := jwtClaims{Iss: "enablebanking.com", Aud: "api.enablebanking.com", Iat: now.Unix(), Exp: now.Add(time.Hour).Unix()}
	if claims != want {
		t.Errorf("claims = %+v, want %+v", claims, want)
	}

	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}

	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
		t.Errorf("signature does not verify: %v", err)
	}
}

func TestSignerTokenTTL(t *testing.T) {
	t.Parallel()

	signer, err := NewSigner("app", pkcs1PEM(newTestKey(t)))
	if err != nil {
		t.Fatalf("new signer: %v", err)
	}

	tests := []struct {
		name    string
		ttl     time.Duration
		wantErr bool
	}{
		{name: "one second", ttl: time.Second},
		{name: "maximum", ttl: MaxTokenTTL},
		{name: "zero", ttl: 0, wantErr: true},
		{name: "negative", ttl: -time.Minute, wantErr: true},
		{name: "below one second", ttl: 500 * time.Millisecond, wantErr: true},
		{name: "over maximum", ttl: MaxTokenTTL + time.Second, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := signer.Token(tt.ttl)
			if tt.wantErr != errors.Is(err, ErrInvalidTTL) {
				t.Fatalf("error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestSignerTokenZeroValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		signer *Signer
	}{
		{name: "zero value", signer: &Signer{}},
		{name: "app id without key", signer: &Signer{appID: "app"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := tt.signer.Token(time.Hour); !errors.Is(err, ErrInvalidKey) {
				t.Fatalf("error = %v, want ErrInvalidKey", err)
			}
		})
	}
}

func TestSignerTokenNilClock(t *testing.T) {
	t.Parallel()

	signer := &Signer{appID: "app", key: newTestKey(t)}

	if _, err := signer.Token(time.Hour); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestInvalidKeyErrorHasNoKeyMaterial(t *testing.T) {
	t.Parallel()

	_, err := NewSigner("app", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("secretbytes")}))
	if err == nil {
		t.Fatal("expected an error")
	}

	if strings.Contains(err.Error(), "secretbytes") {
		t.Errorf("error leaks key material: %v", err)
	}
}

func decodePart(t *testing.T, part string, v any) {
	t.Helper()

	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		t.Fatalf("decode part: %v", err)
	}

	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("unmarshal part: %v", err)
	}
}
