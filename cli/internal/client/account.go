package client

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/riftroot/morana-manifold/cli/internal/licence"
)

// ConfigDir holds the licence and the revocation cache. MORANA_CONFIG_DIR
// overrides the user config dir (tests, and machines with an odd home).
func ConfigDir() (string, error) {
	if d := os.Getenv("MORANA_CONFIG_DIR"); d != "" {
		return d, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "morana"), nil
}

func LicencePath() (string, error) {
	d, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "licence"), nil
}

func RevocationsPath() (string, error) {
	d, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "revocations"), nil
}

// Source says where the licence in use came from.
type Source string

const (
	SourceNone Source = ""
	SourceEnv  Source = "MORANA_LICENCE"
	SourceFile Source = "file"
)

// ErrNoLicence means nothing is installed: the machine is on Guard Local.
var ErrNoLicence = errors.New("no licence installed")

// ErrRevoked means the installed licence's subject is on the signed revocation list.
var ErrRevoked = errors.New("this licence has been revoked")

func readLicence() (string, Source, error) {
	if v := strings.TrimSpace(os.Getenv("MORANA_LICENCE")); v != "" {
		return v, SourceEnv, nil
	}
	p, err := LicencePath()
	if err != nil {
		return "", SourceNone, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return "", SourceNone, ErrNoLicence
	}
	if err != nil {
		return "", SourceNone, err
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", SourceNone, ErrNoLicence
	}
	return tok, SourceFile, nil
}

// Entitlement is what this machine is licensed for, decided offline. Err
// explains why a licence that exists does not count (forged, expired,
// revoked); ErrNoLicence when there is none. Claims is only meaningful when
// Err is nil.
type Entitlement struct {
	Claims licence.Claims
	Token  string
	Source Source
	Err    error
}

func (e Entitlement) Licensed() bool { return e.Err == nil }

// Lifetime reports whether the local Guard Lifetime rules apply. A hosted
// plan includes them.
func (e Entitlement) Lifetime() bool {
	return e.Licensed() && (e.Claims.Has("guard-lifetime") || e.Claims.Has("guard-hosted"))
}

func (e Entitlement) Hosted() bool { return e.Licensed() && e.Claims.Has("guard-hosted") }

// Resolve reads the licence and checks signature, dates and the cached
// revocation list. It makes no network call.
func (c *Client) Resolve(now time.Time) Entitlement {
	tok, src, err := readLicence()
	if err != nil {
		return Entitlement{Err: err}
	}
	claims, err := licence.Verify(c.Pub, tok, now)
	e := Entitlement{Claims: claims, Token: tok, Source: src, Err: err}
	if err != nil {
		return e
	}
	revs, rerr := LoadRevocations(c.Pub)
	if rerr != nil {
		e.Err = fmt.Errorf("revocation cache unreadable, treating the licence as not usable until `morana refresh` repairs it: %w", rerr)
		return e
	}
	if revs.Has(claims.Sub) {
		e.Err = ErrRevoked
	}
	return e
}

// NewLicensed is a client for commands that need an account. It fails with the
// reason when the machine has no usable licence.
func NewLicensed() (*Client, error) {
	c, err := NewOffline()
	if err != nil {
		return nil, err
	}
	e := c.Resolve(time.Now())
	if e.Err != nil {
		if errors.Is(e.Err, ErrNoLicence) {
			return nil, fmt.Errorf("%w: run `morana login`, or `morana licence install <file>`", e.Err)
		}
		return nil, e.Err
	}
	c.Licence, c.Claims = e.Token, e.Claims
	return c, c.Connect()
}

// NewForRefresh is a client carrying the stored licence even if it has
// expired, so `morana refresh` can swap an expired licence for a current one.
// A forged or malformed licence is still refused.
func NewForRefresh() (*Client, Source, error) {
	c, err := New()
	if err != nil {
		return nil, SourceNone, err
	}
	tok, src, err := readLicence()
	if err != nil {
		if errors.Is(err, ErrNoLicence) {
			return nil, src, fmt.Errorf("%w: run `morana login` first", err)
		}
		return nil, src, err
	}
	claims, err := licence.Verify(c.Pub, tok, time.Now())
	if err != nil && !errors.Is(err, licence.ErrExpired) {
		return nil, src, err
	}
	c.Licence, c.Claims = tok, claims
	return c, src, nil
}

// InstallLicence verifies a licence offline and stores it (0600).
func InstallLicence(pub ed25519.PublicKey, tok string) (licence.Claims, string, error) {
	tok = strings.TrimSpace(tok)
	claims, err := licence.Verify(pub, tok, time.Now())
	if err != nil {
		return claims, "", fmt.Errorf("refusing to install: %w", err)
	}
	p, err := LicencePath()
	if err != nil {
		return claims, "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return claims, "", err
	}
	if err := os.WriteFile(p, []byte(tok+"\n"), 0o600); err != nil {
		return claims, "", err
	}
	return claims, p, nil
}

// RemoveLicence deletes the stored licence file. It reports whether one existed.
func RemoveLicence() (bool, error) {
	p, err := LicencePath()
	if err != nil {
		return false, err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// LoadRevocations reads the cached revocation list, verified against pub. No
// cache is an empty list. A cache that does not verify is an error: it is
// never silently ignored.
func LoadRevocations(pub ed25519.PublicKey) (licence.Revocations, error) {
	p, err := RevocationsPath()
	if err != nil {
		return licence.Revocations{}, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return licence.Revocations{V: 1}, nil
	}
	if err != nil {
		return licence.Revocations{}, err
	}
	return licence.VerifyRevocations(pub, string(b))
}

// SaveRevocations verifies a list from the service and caches it. A list
// older than the cached one is refused, so a replayed old list cannot
// un-revoke anything.
func SaveRevocations(pub ed25519.PublicKey, list string) (licence.Revocations, error) {
	r, err := licence.VerifyRevocations(pub, list)
	if err != nil {
		return r, err
	}
	have, err := LoadRevocations(pub)
	if err != nil {
		have = licence.Revocations{} // a corrupt cache is replaced by a verified list
	}
	if r.Iat < have.Iat {
		return have, fmt.Errorf("revocations: list from %d is older than the cached one from %d", r.Iat, have.Iat)
	}
	p, err := RevocationsPath()
	if err != nil {
		return r, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return r, err
	}
	return r, os.WriteFile(p, []byte(strings.TrimSpace(list)+"\n"), 0o600)
}
