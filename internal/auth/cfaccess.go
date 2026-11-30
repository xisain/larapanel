package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

// CFAccessVerifier validates Cloudflare Zero Trust Access JWTs (Cf-Access-Jwt-Assertion).
type CFAccessVerifier struct {
	mu       sync.RWMutex
	team     string
	aud      string
	keys     map[string]*rsa.PublicKey
	fetched  time.Time
	client   *http.Client
}

type cfJWTHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type cfJWTClaims struct {
	Aud   []string `json:"aud"`
	Email string   `json:"email"`
	Iss   string   `json:"iss"`
	Exp   int64    `json:"exp"`
	Nbf   int64    `json:"nbf"`
}

type cfCertsResponse struct {
	Keys []struct {
		Kid string `json:"kid"`
		Kty string `json:"kty"`
		N   string `json:"n"`
		E   string `json:"e"`
	} `json:"keys"`
}

// NewCFAccessVerifier constructs a Cloudflare Access JWT verifier.
func NewCFAccessVerifier(team, aud string) *CFAccessVerifier {
	return &CFAccessVerifier{
		team:   strings.TrimSpace(team),
		aud:    strings.TrimSpace(aud),
		keys:   make(map[string]*rsa.PublicKey),
		client: &http.Client{Timeout: 5 * time.Second},
	}
}

// Configure updates team and audience settings at runtime.
func (v *CFAccessVerifier) Configure(team, aud string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	team = strings.TrimSpace(team)
	aud = strings.TrimSpace(aud)
	if v.team != team {
		v.keys = make(map[string]*rsa.PublicKey)
		v.fetched = time.Time{}
	}
	v.team = team
	v.aud = aud
}

// Enabled reports whether both team and audience are configured.
func (v *CFAccessVerifier) Enabled() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.team != "" && v.aud != ""
}

// Verify checks the RS256 signature, issuer, audience, and expiry of the Cf-Access-Jwt-Assertion header.
func (v *CFAccessVerifier) Verify(ctx context.Context, token string) (string, error) {
	v.mu.RLock()
	team := v.team
	aud := v.aud
	v.mu.RUnlock()

	if team == "" || aud == "" {
		return "", errors.New("cloudflare access not configured")
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("invalid jwt format")
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", fmt.Errorf("decode jwt header: %w", err)
	}
	var hdr cfJWTHeader
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		return "", fmt.Errorf("parse jwt header: %w", err)
	}
	if hdr.Alg != "RS256" || hdr.Kid == "" {
		return "", errors.New("unsupported jwt alg or missing kid")
	}

	pubKey, err := v.getKey(ctx, team, hdr.Kid)
	if err != nil {
		return "", err
	}

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", fmt.Errorf("decode jwt signature: %w", err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, digest[:], sig); err != nil {
		return "", errors.New("invalid cloudflare access signature")
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("decode jwt claims: %w", err)
	}
	var claims cfJWTClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return "", fmt.Errorf("parse jwt claims: %w", err)
	}

	now := time.Now().Unix()
	if claims.Exp <= now {
		return "", errors.New("cloudflare access token expired")
	}
	if claims.Nbf > now+60 {
		return "", errors.New("cloudflare access token not yet valid")
	}

	expectedIss := fmt.Sprintf("https://%s.cloudflareaccess.com", team)
	if !strings.EqualFold(strings.TrimRight(claims.Iss, "/"), expectedIss) {
		return "", errors.New("cloudflare access issuer mismatch")
	}

	audMatched := false
	for _, a := range claims.Aud {
		if a == aud {
			audMatched = true
			break
		}
	}
	if !audMatched {
		return "", errors.New("cloudflare access audience mismatch")
	}
	if claims.Email == "" {
		return "", errors.New("cloudflare access email claim missing")
	}
	return strings.ToLower(strings.TrimSpace(claims.Email)), nil
}

func (v *CFAccessVerifier) getKey(ctx context.Context, team, kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	k := v.keys[kid]
	fresh := time.Since(v.fetched) < 30*time.Minute
	v.mu.RUnlock()
	if k != nil && fresh {
		return k, nil
	}

	certsURL := fmt.Sprintf("https://%s.cloudflareaccess.com/cdn-cgi/access/certs", team)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, certsURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch cloudflare certs: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cloudflare certs HTTP %d", resp.StatusCode)
	}

	var payload cfCertsResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode cloudflare certs: %w", err)
	}

	parsed := make(map[string]*rsa.PublicKey)
	for _, jwk := range payload.Keys {
		if jwk.Kty != "RSA" {
			continue
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(jwk.N)
		if err != nil {
			continue
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(jwk.E)
		if err != nil {
			continue
		}
		eInt := 0
		for _, b := range eBytes {
			eInt = eInt<<8 + int(b)
		}
		parsed[jwk.Kid] = &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: eInt,
		}
	}

	v.mu.Lock()
	v.keys = parsed
	v.fetched = time.Now()
	v.mu.Unlock()

	key := parsed[kid]
	if key == nil {
		return nil, fmt.Errorf("signing key %q not found in cloudflare certs", kid)
	}
	return key, nil
}
