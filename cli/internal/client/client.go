// Package client is the thin adapter's only path to the hosted core. It
// carries no policy: it verifies the licence offline, sends requests, and
// returns what the core decided.
package client

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/riftroot/morana-manifold/cli/internal/licence"
)

// ProductionPublicKey is the public half of the production licence signing key.
const ProductionPublicKey = "41TFpVJt-owI50KaiGxtuLFUeW00yUPxEBByLvjtCVs"

// DefaultCoreURL is where every public path lives; MORANA_CORE_URL overrides it.
const DefaultCoreURL = "https://moranamanifold.com"

// UserAgent names this CLI to the core ("morana/<version> (<os> <arch>)"); /device shows it before a
// passkey approves a sign-in. Set once by main.
var UserAgent string

type Client struct {
	BaseURL string
	Licence string
	Claims  licence.Claims
	Pub     ed25519.PublicKey
	HTTP    *http.Client
}

// APIError is a non-2xx answer from the core, kept whole so callers can act
// on the status (426 = adapter too old).
type APIError struct {
	Status int
	Code   string
	Detail string
}

func (e *APIError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("Morana Manifold %d %s: %s", e.Status, e.Code, e.Detail)
	}
	return fmt.Sprintf("Morana Manifold %d %s", e.Status, e.Code)
}

// TrustAnchor is the key licences and releases must verify against. Only Go
// code (tests) can change it; there is deliberately no env or flag override.
var TrustAnchor = ProductionPublicKey

func publicKey() (ed25519.PublicKey, error) {
	return licence.ParsePublicKey(TrustAnchor)
}

// coreURL refuses plain http except on loopback, so a licence is never sent
// in the clear.
// It is an internal setting, not something buyers touch.
func coreURL() (string, error) {
	v := os.Getenv("MORANA_CORE_URL")
	if v == "" {
		return DefaultCoreURL, nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("MORANA_CORE_URL %q is not a URL", v)
	}
	h := u.Hostname()
	loopback := h == "localhost" || net.ParseIP(h) != nil && net.ParseIP(h).IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return "", fmt.Errorf("MORANA_CORE_URL must be https (http only for loopback): %q", v)
	}
	return strings.TrimRight(v, "/"), nil
}

// NewOffline is a client that can verify licences and releases but has no
// service address yet: Guard Local and `morana status` need nothing more, and
// must never reach the network.
func NewOffline() (*Client, error) {
	pub, err := publicKey()
	if err != nil {
		return nil, err
	}
	return &Client{Pub: pub}, nil
}

// Connect gives the client its service address and HTTP client.
func (c *Client) Connect() error {
	base, err := coreURL()
	if err != nil {
		return err
	}
	c.BaseURL = base
	c.HTTP = &http.Client{Timeout: 60 * time.Second}
	return nil
}

// New builds an unlicensed client that can reach the service (handshake, device sign-in).
func New() (*Client, error) {
	c, err := NewOffline()
	if err != nil {
		return nil, err
	}
	return c, c.Connect()
}

func (c *Client) Do(method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("content-type", "application/json")
	}
	if UserAgent != "" {
		req.Header.Set("user-agent", UserAgent)
	}
	if c.Licence != "" {
		req.Header.Set("authorization", "Bearer "+c.Licence)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("Morana Manifold is unreachable: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("read Morana Manifold response: %w", err)
	}
	if res.StatusCode/100 != 2 {
		var e struct {
			Error  string `json:"error"`
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(raw, &e)
		apiErr := &APIError{Status: res.StatusCode, Code: e.Error, Detail: e.Detail}
		if res.StatusCode == http.StatusUpgradeRequired && out != nil {
			if err := json.Unmarshal(raw, out); err != nil {
				return fmt.Errorf("decode 426 body: %w", err)
			}
		}
		if apiErr.Code == "" {
			apiErr.Code = strings.TrimSpace(string(raw))
		}
		return apiErr
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode Morana Manifold response: %w", err)
	}
	return nil
}
