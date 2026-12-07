// Package update applies a release the core offered in the handshake, after
// checking its sha256 and its Ed25519 release signature.
package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/riftroot/morana-manifold/cli/internal/licence"
)

type Release struct {
	Version  string `json:"version"`
	Platform string `json:"platform"`
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	Sig      string `json:"sig"`  // mmrel1 signature, for copies that predate release times
	Sig2     string `json:"sig2"` // mmrel2 signature, which also covers ReleasedAt
	// ReleasedAt is when the release was made (unix seconds), covered by Sig2.
	// A licence with updates_until applies only releases made on or before it.
	ReleasedAt int64 `json:"released_at,omitempty"`
}

var ErrRejected = errors.New("update: release rejected")

// Verify checks the bytes against the release's sha256 and signature. A
// release is signed in one of two ways: mmrel2 (Sig2) covers the release time
// as well, and mmrel1 (Sig) does not. When requireDated is set (a licence with
// an update window) only a valid mmrel2 signature will do, because the window
// is checked against the release time and an unsigned time proves nothing.
func Verify(pub ed25519.PublicKey, r Release, bin []byte, requireDated bool) error {
	sum := sha256.Sum256(bin)
	got := hex.EncodeToString(sum[:])
	if !strings.EqualFold(got, r.SHA256) {
		return fmt.Errorf("%w: sha256 %s, release says %s", ErrRejected, got, r.SHA256)
	}
	if r.Sig2 != "" && r.ReleasedAt > 0 {
		if sig, err := licence.DecodeKey(r.Sig2); err == nil && len(sig) == ed25519.SignatureSize &&
			ed25519.Verify(pub, licence.ReleaseMessage2(r.Version, r.Platform, got, r.ReleasedAt), sig) {
			return nil
		}
		if requireDated {
			return fmt.Errorf("%w: the signature over the release time does not verify", ErrRejected)
		}
	} else if requireDated {
		return fmt.Errorf("%w: this licence has an update window and the release has no signed release time", ErrRejected)
	}
	sig, err := licence.DecodeKey(r.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("%w: malformed signature", ErrRejected)
	}
	if !ed25519.Verify(pub, licence.ReleaseMessage(r.Version, r.Platform, got), sig) {
		return fmt.Errorf("%w: signature does not verify", ErrRejected)
	}
	return nil
}

// ErrNotCovered means the licence's update window ended before this release.
var ErrNotCovered = errors.New("update: not covered by this licence")

// Covered reports whether a release falls inside a licence's update window.
// updatesUntil 0 means the licence has no limit. A release with no date
// cannot be shown to be inside a window, so it is refused.
func Covered(r Release, updatesUntil int64) error {
	if updatesUntil <= 0 {
		return nil
	}
	if r.ReleasedAt <= 0 {
		return fmt.Errorf("%w: release %s carries no date to check against updates until %s", ErrNotCovered, r.Version, time.Unix(updatesUntil, 0).UTC().Format("2006-01-02"))
	}
	if r.ReleasedAt > updatesUntil {
		return fmt.Errorf("%w: release %s is from %s, after this licence's updates ended on %s",
			ErrNotCovered, r.Version, time.Unix(r.ReleasedAt, 0).UTC().Format("2006-01-02"), time.Unix(updatesUntil, 0).UTC().Format("2006-01-02"))
	}
	return nil
}

// Newer reports whether x.y.z a is strictly newer than b.
func Newer(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			fmt.Sscanf(pa[i], "%d", &x)
		}
		if i < len(pb) {
			fmt.Sscanf(pb[i], "%d", &y)
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// Apply downloads, verifies and atomically replaces target. It refuses a
// release for another platform or one that is not newer than current, so a
// validly signed old or foreign binary cannot be substituted.
func Apply(pub ed25519.PublicKey, r Release, hc *http.Client, target, current, platform string, updatesUntil int64) error {
	if err := Covered(r, updatesUntil); err != nil {
		return err
	}
	if r.Platform != platform {
		return fmt.Errorf("%w: release is for %s, this is %s", ErrRejected, r.Platform, platform)
	}
	if !Newer(r.Version, current) {
		return fmt.Errorf("%w: release %s is not newer than %s", ErrRejected, r.Version, current)
	}
	if !strings.HasPrefix(r.URL, "https://") {
		return fmt.Errorf("%w: url must be https", ErrRejected)
	}
	res, err := hc.Get(r.URL)
	if err != nil {
		return fmt.Errorf("update: download: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("update: download %s: HTTP %d", r.URL, res.StatusCode)
	}
	bin, err := io.ReadAll(io.LimitReader(res.Body, 256<<20))
	if err != nil {
		return fmt.Errorf("update: download: %w", err)
	}
	if err := Verify(pub, r, bin, updatesUntil > 0); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".morana-update-*")
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return fmt.Errorf("update: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("update: write: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return fmt.Errorf("update: chmod: %w", err)
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return fmt.Errorf("update: replace %s: %w", target, err)
	}
	return nil
}
