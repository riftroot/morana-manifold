// Package licence signs and verifies Morana Manifold offline licences.
//
// A licence is "mml1.<b64url(claims JSON)>.<b64url(ed25519 sig)>"; the
// signature covers the ASCII bytes "mml1.<b64url(claims JSON)>". The core
// (core/src/licence.ts) verifies the same format; testdata/licence-vectors.json
// holds the shared vectors both test suites read.
package licence

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const Prefix = "mml1."

var (
	ErrFormat    = errors.New("licence: malformed token")
	ErrSignature = errors.New("licence: signature does not verify")
	ErrExpired   = errors.New("licence: expired")
	ErrNotYet    = errors.New("licence: not yet valid")
	ErrClaims    = errors.New("licence: invalid claims")
)

type Claims struct {
	V        int      `json:"v"`
	Sub      string   `json:"sub"`
	Tier     string   `json:"tier"`
	Features []string `json:"features"`
	Iat      int64    `json:"iat"`
	Exp      int64    `json:"exp"`
	// Optional claims: licences minted before they existed still verify.
	Name         string `json:"name,omitempty"`          // display name, shown as "Licensed to <name>"
	Kind         string `json:"kind,omitempty"`          // paid | colleague | edu | nonprofit
	Team         string `json:"team,omitempty"`          // the team account's sub for a Team seat
	UpdatesUntil int64  `json:"updates_until,omitempty"` // releases made after this are not applied
}

// Kinds is the closed set of values the kind claim may hold.
var Kinds = []string{"paid", "colleague", "edu", "nonprofit"}

// Scope is the account that owns credits, queue and lessons: the team when
// the licence is a Team seat, else the licence's own sub.
func (c Claims) Scope() string {
	if c.Team != "" {
		return c.Team
	}
	return c.Sub
}

func (c Claims) Has(feature string) bool {
	for _, f := range c.Features {
		if f == feature {
			return true
		}
	}
	return false
}

func (c Claims) validate() error {
	if c.V != 1 || c.Sub == "" || c.Tier == "" || c.Exp <= c.Iat || c.UpdatesUntil < 0 {
		return ErrClaims
	}
	if c.Kind != "" {
		ok := false
		for _, k := range Kinds {
			ok = ok || k == c.Kind
		}
		if !ok {
			return ErrClaims
		}
	}
	return nil
}

var b64 = base64.RawURLEncoding

func Sign(priv ed25519.PrivateKey, c Claims) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	body, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("licence: marshal claims: %w", err)
	}
	signed := Prefix + b64.EncodeToString(body)
	return signed + "." + b64.EncodeToString(ed25519.Sign(priv, []byte(signed))), nil
}

func Verify(pub ed25519.PublicKey, token string, now time.Time) (Claims, error) {
	var c Claims
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, Prefix) || len(pub) != ed25519.PublicKeySize {
		return c, ErrFormat
	}
	dot := strings.LastIndexByte(token, '.')
	if dot <= len(Prefix) {
		return c, ErrFormat
	}
	signed, sigPart := token[:dot], token[dot+1:]
	sig, err := b64.DecodeString(sigPart)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return c, ErrFormat
	}
	if !ed25519.Verify(pub, []byte(signed), sig) {
		return c, ErrSignature
	}
	body, err := b64.DecodeString(signed[len(Prefix):])
	if err != nil {
		return c, ErrFormat
	}
	if err := json.Unmarshal(body, &c); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return Claims{}, ErrClaims // well-formed JSON, wrong field type: same verdict as the core
		}
		return c, ErrFormat
	}
	if err := c.validate(); err != nil {
		return c, err
	}
	switch t := now.Unix(); {
	case t < c.Iat:
		return c, ErrNotYet
	case t >= c.Exp:
		return c, ErrExpired
	}
	return c, nil
}

// ReleaseMessage is what the release signature covers. The "mmrel1:" domain
// tag keeps a release signature from ever verifying as a licence and back.
func ReleaseMessage(version, platform, sha256hex string) []byte {
	return []byte("mmrel1:" + version + ":" + platform + ":" + strings.ToLower(sha256hex))
}

// ReleaseMessage2 is what a v2 release signature covers: the same fields plus
// the release time, so updates_until can be checked against a signed date.
func ReleaseMessage2(version, platform, sha256hex string, releasedAt int64) []byte {
	return []byte("mmrel2:" + version + ":" + platform + ":" + strings.ToLower(sha256hex) + ":" + strconv.FormatInt(releasedAt, 10))
}

func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	raw, err := b64.DecodeString(strings.TrimSpace(s))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("licence: public key must be %d bytes base64url", ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

func EncodeKey(b []byte) string { return b64.EncodeToString(b) }
func DecodeKey(s string) ([]byte, error) {
	return b64.DecodeString(strings.TrimSpace(s))
}
