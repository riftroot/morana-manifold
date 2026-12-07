package licence

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Test keys come from a hash of a label so no key literal lives in the repo.
func testKey(label string) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("morana-manifold test vector " + label))
	return ed25519.NewKeyFromSeed(seed[:])
}

type vectorFile struct {
	PublicKey string            `json:"public_key"`
	Now       int64             `json:"now"`
	Tokens    map[string]string `json:"tokens"`
	Expect    map[string]string `json:"expect"`
	// ClaimsExpect lists the optional claims a verified token must expose.
	ClaimsExpect   map[string]map[string]any `json:"claims_expect"`
	ReleaseMessage string                    `json:"release_message"`
	ReleaseSig     string                    `json:"release_sig"`
	// mmrel2 covers the release time as well.
	Release2Message string `json:"release2_message"`
	Release2Sig     string `json:"release2_sig"`
	// Revocation lists: the list text, the subs it names, and the verdict per case.
	Revocations      map[string]string `json:"revocations"`
	RevokedSubs      []string          `json:"revoked_subs"`
	RevocationExpect map[string]string `json:"revocation_expect"`
}

// signRaw signs arbitrary claim JSON, so a vector can carry a claim of the
// wrong type, which Sign refuses to produce.
func signRaw(k ed25519.PrivateKey, claims map[string]any) string {
	body, _ := json.Marshal(claims)
	signed := Prefix + b64.EncodeToString(body)
	return signed + "." + b64.EncodeToString(ed25519.Sign(k, []byte(signed)))
}

const vectorPath = "../../../testdata/licence-vectors.json"

func buildVectors(t *testing.T) vectorFile {
	t.Helper()
	k1, k2 := testKey("primary"), testKey("other")
	now := int64(1796515200) // 2026-12-04T00:00:00Z
	good := Claims{V: 1, Sub: "vector@test", Tier: "pro", Features: []string{"guard", "research", "queue", "lessons", "land"}, Iat: now - 3600, Exp: now + 86400}
	expired := good
	expired.Exp = now - 1
	future := good
	future.Iat, future.Exp = now+60, now+86400
	free := good
	free.Tier, free.Features = "free", []string{"guard"}

	sign := func(k ed25519.PrivateKey, c Claims) string {
		tok, err := Sign(k, c)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	named := good
	named.Name, named.Kind = "Ada Lovelace", "colleague"
	seat := good
	seat.Team, seat.Kind = "team-acme", "paid"
	capped := good
	capped.UpdatesUntil = now + 2*365*86400
	base := map[string]any{"v": 1, "sub": "vector@test", "tier": "pro", "features": []string{"guard-lifetime"}, "iat": now - 3600, "exp": now + 86400}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for a, b := range base {
			m[a] = b
		}
		m[k] = v
		return m
	}
	valid := sign(k1, good)
	// tampered: claims of the free licence, signature of the pro one.
	freeTok := sign(k1, free)
	tampered := freeTok[:len(freeTok)-86] + valid[len(valid)-86:]
	revList, err := SignRevocations(k1, now, []string{"vector-old@test", "revoked@test"})
	if err != nil {
		t.Fatal(err)
	}
	revOther, _ := SignRevocations(k1, now, []string{"someone-else@test"})
	revWrong, _ := SignRevocations(k2, now, []string{"revoked@test", "vector-old@test"})
	binSum := sha256.Sum256([]byte("release bytes"))
	rel2Msg := ReleaseMessage2("0.2.0", "darwin-arm64", hex.EncodeToString(binSum[:]), now-86400)
	relMsg := ReleaseMessage("0.2.0", "darwin-arm64", hex.EncodeToString(binSum[:]))
	return vectorFile{
		PublicKey: EncodeKey(k1.Public().(ed25519.PublicKey)),
		Now:       now,
		Tokens: map[string]string{
			"valid":                  valid,
			"free":                   freeTok,
			"expired":                sign(k1, expired),
			"not_yet":                sign(k1, future),
			"wrong_key":              sign(k2, good),
			"tampered":               tampered,
			"malformed":              "mml1.not-a-licence",
			"named":                  sign(k1, named),
			"team_seat":              sign(k1, seat),
			"updates_until":          sign(k1, capped),
			"kind_unknown":           signRaw(k1, with("kind", "vip")),
			"name_not_text":          signRaw(k1, with("name", 5)),
			"updates_until_negative": signRaw(k1, with("updates_until", -1)),
		},
		Expect: map[string]string{
			"valid": "ok", "free": "ok", "expired": "expired", "not_yet": "not_yet",
			"wrong_key": "signature", "tampered": "signature", "malformed": "format",
			"named": "ok", "team_seat": "ok", "updates_until": "ok",
			"kind_unknown": "claims", "name_not_text": "claims", "updates_until_negative": "claims",
		},
		ClaimsExpect: map[string]map[string]any{
			"named":         {"name": "Ada Lovelace", "kind": "colleague"},
			"team_seat":     {"team": "team-acme", "kind": "paid", "scope": "team-acme"},
			"updates_until": {"updates_until": float64(capped.UpdatesUntil)},
			"valid":         {"scope": "vector@test"},
		},
		Revocations: map[string]string{
			"list":       revList,
			"tampered":   revList[:len(revList)-86] + revOther[len(revOther)-86:],
			"wrong_key":  revWrong,
			"not_a_list": "mmrev1.nope",
		},
		RevokedSubs:      []string{"revoked@test", "vector-old@test"},
		RevocationExpect: map[string]string{"list": "ok", "tampered": "bad", "wrong_key": "bad", "not_a_list": "bad"},
		ReleaseMessage:   string(relMsg),
		ReleaseSig:       EncodeKey(ed25519.Sign(k1, relMsg)),
		Release2Message:  string(rel2Msg),
		Release2Sig:      EncodeKey(ed25519.Sign(k1, rel2Msg)),
	}
}

// The checked-in vectors are what core/test/licence.test.ts reads, so Go and
// TypeScript are held to the same bytes. MORANA_WRITE_VECTORS=1 regenerates.
func TestVectorsMatchCheckedIn(t *testing.T) {
	v := buildVectors(t)
	want, _ := json.MarshalIndent(v, "", "  ")
	want = append(want, '\n')
	if os.Getenv("MORANA_WRITE_VECTORS") == "1" {
		if err := os.WriteFile(filepath.Clean(vectorPath), want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(filepath.Clean(vectorPath))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("testdata/licence-vectors.json drifted from the generator; rerun with MORANA_WRITE_VECTORS=1")
	}
}

func TestVerifyVectors(t *testing.T) {
	v := buildVectors(t)
	pub, err := ParsePublicKey(v.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	errFor := map[string]error{"expired": ErrExpired, "not_yet": ErrNotYet, "signature": ErrSignature, "format": ErrFormat, "claims": ErrClaims}
	for name, tok := range v.Tokens {
		c, err := Verify(pub, tok, time.Unix(v.Now, 0))
		want := v.Expect[name]
		if want == "ok" {
			if err != nil {
				t.Errorf("%s: known-good refused: %v", name, err)
			}
			continue
		}
		if !errors.Is(err, errFor[want]) {
			t.Errorf("%s: known-bad gave %v (claims %+v), want %v", name, err, c, errFor[want])
		}
	}
}

func TestFeatureGate(t *testing.T) {
	v := buildVectors(t)
	pub, _ := ParsePublicKey(v.PublicKey)
	c, err := Verify(pub, v.Tokens["free"], time.Unix(v.Now, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Has("guard") || c.Has("research") {
		t.Fatalf("free tier features wrong: %v", c.Features)
	}
}

func TestSignRefusesBadClaims(t *testing.T) {
	if _, err := Sign(testKey("primary"), Claims{V: 1, Sub: "x", Tier: "pro", Iat: 10, Exp: 5}); !errors.Is(err, ErrClaims) {
		t.Fatalf("exp<iat accepted: %v", err)
	}
}

func TestReleaseSignatureDomainSeparated(t *testing.T) {
	v := buildVectors(t)
	pub, _ := ParsePublicKey(v.PublicKey)
	sig, _ := DecodeKey(v.ReleaseSig)
	if !ed25519.Verify(pub, []byte(v.ReleaseMessage), sig) {
		t.Fatal("release vector does not verify")
	}
	// A release signature presented as a licence must not verify.
	if _, err := Verify(pub, Prefix+"eyJ2IjoxfQ."+v.ReleaseSig, time.Unix(v.Now, 0)); !errors.Is(err, ErrSignature) {
		t.Fatalf("release sig accepted as licence: %v", err)
	}
}

func TestOptionalClaimsRoundTrip(t *testing.T) {
	v := buildVectors(t)
	pub, _ := ParsePublicKey(v.PublicKey)
	for name, want := range v.ClaimsExpect {
		c, err := Verify(pub, v.Tokens[name], time.Unix(v.Now, 0))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := map[string]any{"name": c.Name, "kind": c.Kind, "team": c.Team, "updates_until": float64(c.UpdatesUntil), "scope": c.Scope()}
		for k, w := range want {
			if got[k] != w {
				t.Errorf("%s: %s = %v, want %v", name, k, got[k], w)
			}
		}
	}
}

func TestRevocationVectors(t *testing.T) {
	v := buildVectors(t)
	pub, _ := ParsePublicKey(v.PublicKey)
	for name, list := range v.Revocations {
		r, err := VerifyRevocations(pub, list)
		if want := v.RevocationExpect[name]; (want == "ok") != (err == nil) {
			t.Errorf("%s: want %s, got err %v", name, want, err)
		}
		if err == nil && (!r.Has("revoked@test") || r.Has("vector@test")) {
			t.Errorf("%s: wrong subs %v", name, r.Subs)
		}
	}
	if _, err := SignRevocations(testKey("primary"), 5, nil); err == nil {
		t.Error("an empty revocation list was signed")
	}
}

func TestReleaseV2SignatureCoversTheTime(t *testing.T) {
	v := buildVectors(t)
	pub, _ := ParsePublicKey(v.PublicKey)
	sig, _ := DecodeKey(v.Release2Sig)
	if !ed25519.Verify(pub, []byte(v.Release2Message), sig) {
		t.Fatal("mmrel2 vector does not verify")
	}
	altered := strings.TrimSuffix(v.Release2Message, strconv.FormatInt(v.Now-86400, 10)) + strconv.FormatInt(v.Now-86401, 10)
	if ed25519.Verify(pub, []byte(altered), sig) {
		t.Fatal("an altered release time still verifies")
	}
	if ed25519.Verify(pub, []byte(strings.Replace(v.Release2Message, "mmrel2", "mmrel1", 1)), sig) {
		t.Fatal("mmrel2 signature verifies as mmrel1")
	}
}
