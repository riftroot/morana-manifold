package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riftroot/morana-manifold/cli/internal/client"
	"github.com/riftroot/morana-manifold/cli/internal/licence"
)

var testKey = func() ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("morana cli test key"))
	return ed25519.NewKeyFromSeed(seed[:])
}()

// env isolates a test: its own config and lock dirs, the test trust anchor,
// and no licence in the environment.
func env(t *testing.T) {
	t.Helper()
	t.Setenv("MORANA_CONFIG_DIR", t.TempDir())
	t.Setenv("MORANA_LOCK_DIR", t.TempDir())
	t.Setenv("MORANA_LICENCE", "")
	t.Setenv("MORANA_NO_BROWSER", "1")
	old := client.TrustAnchor
	client.TrustAnchor = licence.EncodeKey(testKey.Public().(ed25519.PublicKey))
	t.Cleanup(func() { client.TrustAnchor = old })
}

func mint(t *testing.T, c licence.Claims) string {
	t.Helper()
	now := time.Now().Unix()
	if c.V == 0 {
		c.V = 1
	}
	if c.Sub == "" {
		c.Sub = "t@t"
	}
	if c.Tier == "" {
		c.Tier = "pro"
	}
	if c.Iat == 0 {
		c.Iat = now - 60
	}
	if c.Exp == 0 {
		c.Exp = now + 30*86400
	}
	tok, err := licence.Sign(testKey, c)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func useLicence(t *testing.T, c licence.Claims) string {
	t.Helper()
	tok := mint(t, c)
	t.Setenv("MORANA_LICENCE", tok)
	return tok
}

// noDial listens and fails the test if anything connects to it, then points
// MORANA_CORE_URL at it. It proves a code path never opens a connection.
func noDial(t *testing.T) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var dialled atomic.Int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			dialled.Add(1)
			conn.Close()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		if n := dialled.Load(); n > 0 {
			t.Errorf("the network was dialled %d time(s); this path must stay offline", n)
		}
	})
	t.Setenv("MORANA_CORE_URL", "http://"+ln.Addr().String())
}

func serve(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	t.Setenv("MORANA_CORE_URL", srv.URL)
	return srv
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

type hookResult struct {
	Decision string
	Reason   string
	Stderr   string
	Raw      string
}

func hookCall(t *testing.T, in map[string]any) hookResult {
	t.Helper()
	b, _ := json.Marshal(in)
	var out, errb bytes.Buffer
	if rc := cmdHook([]string{"pretooluse"}, bytes.NewReader(b), &out, &errb); rc != 0 {
		t.Fatalf("rc %d: %s", rc, errb.String())
	}
	r := hookResult{Stderr: errb.String(), Raw: out.String()}
	if out.Len() == 0 {
		return r
	}
	var m map[string]map[string]any
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatalf("hook output not JSON: %q", out.String())
	}
	r.Decision, _ = m["hookSpecificOutput"]["permissionDecision"].(string)
	r.Reason, _ = m["hookSpecificOutput"]["permissionDecisionReason"].(string)
	return r
}

func bashHook(t *testing.T, cmd string) hookResult {
	return hookCall(t, map[string]any{"hook_event_name": "PreToolUse", "session_id": "s1", "cwd": "/tmp", "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})
}

func mustContain(t *testing.T, what, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%s missing %q:\n%s", what, w, got)
		}
	}
}
