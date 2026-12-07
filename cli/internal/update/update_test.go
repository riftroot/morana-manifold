package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/riftroot/morana-manifold/cli/internal/licence"
)

func signed(t *testing.T, bin []byte) (ed25519.PublicKey, Release) {
	t.Helper()
	seed := sha256.Sum256([]byte("update test key"))
	k := ed25519.NewKeyFromSeed(seed[:])
	sum := sha256.Sum256(bin)
	h := hex.EncodeToString(sum[:])
	r := Release{Version: "0.2.0", Platform: "darwin-arm64", SHA256: h,
		Sig: licence.EncodeKey(ed25519.Sign(k, licence.ReleaseMessage("0.2.0", "darwin-arm64", h)))}
	return k.Public().(ed25519.PublicKey), r
}

func TestApplyReplacesOnlyAVerifiedBinary(t *testing.T) {
	good := []byte("#!/bin/sh\necho new\n")
	pub, rel := signed(t, good)
	body := good
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(body) }))
	defer srv.Close()
	rel.URL = srv.URL + "/morana"
	target := filepath.Join(t.TempDir(), "morana")
	os.WriteFile(target, []byte("old"), 0o755)

	// known-bad: the server serves different bytes than were signed
	body = []byte("#!/bin/sh\necho evil\n")
	if err := Apply(pub, rel, srv.Client(), target, "0.1.0", "darwin-arm64", 0); !errors.Is(err, ErrRejected) {
		t.Fatalf("tampered binary accepted: %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatal("target changed after a rejected update")
	}
	// known-bad: right bytes, signature for another version
	bad := rel
	bad.Version = "9.9.9"
	body = good
	if err := Apply(pub, bad, srv.Client(), target, "0.1.0", "darwin-arm64", 0); !errors.Is(err, ErrRejected) {
		t.Fatalf("mis-versioned signature accepted: %v", err)
	}
	// known-bad: plain http
	plain := rel
	plain.URL = "http://example.invalid/morana"
	if err := Apply(pub, plain, srv.Client(), target, "0.1.0", "darwin-arm64", 0); !errors.Is(err, ErrRejected) {
		t.Fatalf("http url accepted: %v", err)
	}
	// known-bad: a validly signed release that is a downgrade, or for another platform
	if err := Apply(pub, rel, srv.Client(), target, "0.2.0", "darwin-arm64", 0); !errors.Is(err, ErrRejected) {
		t.Fatalf("same-version release accepted: %v", err)
	}
	if err := Apply(pub, rel, srv.Client(), target, "0.1.0", "linux-amd64", 0); !errors.Is(err, ErrRejected) {
		t.Fatalf("foreign-platform release accepted: %v", err)
	}
	// known-good
	if err := Apply(pub, rel, srv.Client(), target, "0.1.0", "darwin-arm64", 0); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != string(good) {
		t.Fatal("target not replaced")
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func TestCoveredByUpdatesUntil(t *testing.T) {
	const until = int64(1800000000)
	for name, c := range map[string]struct {
		r     Release
		until int64
		ok    bool
	}{
		"no limit on the licence":     {Release{Version: "0.2.0", ReleasedAt: until + 99999}, 0, true},
		"released before the window":  {Release{Version: "0.2.0", ReleasedAt: until - 1}, until, true},
		"released on the last second": {Release{Version: "0.2.0", ReleasedAt: until}, until, true},
		"released after the window":   {Release{Version: "0.2.0", ReleasedAt: until + 1}, until, false},
		"no date, limited licence":    {Release{Version: "0.2.0"}, until, false},
		"no date, unlimited licence":  {Release{Version: "0.2.0"}, 0, true},
	} {
		err := Covered(c.r, c.until)
		if c.ok != (err == nil) {
			t.Errorf("%s: err = %v", name, err)
		}
		if !c.ok && !errors.Is(err, ErrNotCovered) {
			t.Errorf("%s: wrong error %v", name, err)
		}
	}
}

func dated(t *testing.T, bin []byte, releasedAt int64) (ed25519.PublicKey, Release) {
	t.Helper()
	pub, r := signed(t, bin)
	seed := sha256.Sum256([]byte("update test key"))
	k := ed25519.NewKeyFromSeed(seed[:])
	r.ReleasedAt = releasedAt
	r.Sig2 = licence.EncodeKey(ed25519.Sign(k, licence.ReleaseMessage2(r.Version, r.Platform, r.SHA256, releasedAt)))
	return pub, r
}

func TestVerifyReleaseTimeIsSigned(t *testing.T) {
	bin := []byte("release bytes")
	const until = int64(1800000000)
	pub, rel := dated(t, bin, until-100)

	// Known-good: a limited licence takes an mmrel2 release; an unlimited one takes it too.
	for _, req := range []bool{true, false} {
		if err := Verify(pub, rel, bin, req); err != nil {
			t.Errorf("requireDated=%v: %v", req, err)
		}
	}
	// Known-bad: released_at altered to look older. The mmrel2 signature no longer verifies, and a limited licence gets no fallback.
	forged := rel
	forged.ReleasedAt = until - 10000
	if err := Verify(pub, forged, bin, true); !errors.Is(err, ErrRejected) {
		t.Fatalf("an altered released_at verified for a limited licence: %v", err)
	}
	// Known-bad: an mmrel1-only release, for a limited licence.
	legacy := rel
	legacy.Sig2, legacy.ReleasedAt = "", 0
	if err := Verify(pub, legacy, bin, true); !errors.Is(err, ErrRejected) {
		t.Fatalf("an mmrel1 release was accepted for a limited licence: %v", err)
	}
	// Known-good: the same mmrel1 release is accepted for an unlimited licence.
	if err := Verify(pub, legacy, bin, false); err != nil {
		t.Fatalf("mmrel1 refused for an unlimited licence: %v", err)
	}
	// An mmrel2 signature for other bytes of time is not an mmrel1 signature: sig2 in the sig slot fails.
	swapped := legacy
	swapped.Sig = rel.Sig2
	if err := Verify(pub, swapped, bin, false); !errors.Is(err, ErrRejected) {
		t.Fatalf("an mmrel2 signature verified as mmrel1: %v", err)
	}
}

func TestApplyEnforcesTheWindowAgainstTheSignedTime(t *testing.T) {
	good := []byte("#!/bin/sh\necho new\n")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(good) }))
	defer srv.Close()
	target := filepath.Join(t.TempDir(), "morana")
	os.WriteFile(target, []byte("old"), 0o755)
	const until = int64(1800000000)

	pub, late := dated(t, good, until+100)
	late.URL = srv.URL + "/morana"
	if err := Apply(pub, late, srv.Client(), target, "0.1.0", "darwin-arm64", until); !errors.Is(err, ErrNotCovered) {
		t.Fatalf("a release after the window was applied: %v", err)
	}
	// Known-bad: a late release whose date was rewritten to fall inside the window.
	lie := late
	lie.ReleasedAt = until - 100
	if err := Apply(pub, lie, srv.Client(), target, "0.1.0", "darwin-arm64", until); !errors.Is(err, ErrRejected) {
		t.Fatalf("a rewritten release time was applied: %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatal("target changed after a rejected update")
	}
	// Known-good: an honestly dated release inside the window.
	_, early := dated(t, good, until-100)
	early.URL = srv.URL + "/morana"
	if err := Apply(pub, early, srv.Client(), target, "0.1.0", "darwin-arm64", until); err != nil {
		t.Fatal(err)
	}
}
