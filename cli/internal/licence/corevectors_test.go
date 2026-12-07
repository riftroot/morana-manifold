package licence

import (
	"crypto/ed25519"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// testdata/licence-core-vectors.json is written by the core's own signer (core/test/licence-sign.test.ts
// regenerates it and fails on any drift). These tests prove the Go verifier accepts what the core signs.
type coreVectors struct {
	PublicKey   string            `json:"public_key"`
	Now         int64             `json:"now"`
	Tokens      map[string]string `json:"tokens"`
	Revocations struct {
		Subs []string `json:"subs"`
		List string   `json:"list"`
	} `json:"revocations"`
}

func loadCoreVectors(t *testing.T) (coreVectors, ed25519.PublicKey) {
	t.Helper()
	raw, err := os.ReadFile("../../../testdata/licence-core-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v coreVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	pub, err := ParsePublicKey(v.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return v, pub
}

func TestCoreSignedLicencesVerify(t *testing.T) {
	v, pub := loadCoreVectors(t)
	for _, name := range []string{"paid_pro", "lifetime", "team_seat"} {
		c, err := Verify(pub, v.Tokens[name], time.Unix(v.Now, 0))
		if err != nil {
			t.Errorf("%s: core-signed licence refused by the Go verifier: %v", name, err)
			continue
		}
		if c.Sub != "pol_vector" {
			t.Errorf("%s: sub %q", name, c.Sub)
		}
	}
	c, _ := Verify(pub, v.Tokens["paid_pro"], time.Unix(v.Now, 0))
	if !c.Has("guard-hosted") || !c.Has("research") {
		t.Errorf("paid_pro features lost in transit: %v", c.Features)
	}
}

func TestCoreSignedLicenceKnownBad(t *testing.T) {
	v, pub := loadCoreVectors(t)
	tok := v.Tokens["paid_pro"]
	i := strings.Index(tok, ".") + 5
	flip := byte('A')
	if tok[i] == 'A' {
		flip = 'B'
	}
	if _, err := Verify(pub, tok[:i]+string(flip)+tok[i+1:], time.Unix(v.Now, 0)); err == nil {
		t.Fatal("a tampered core-signed licence verified")
	}
	if _, err := Verify(pub, tok, time.Unix(v.Now+10*86400, 0)); err == nil {
		t.Fatal("an expired core-signed licence verified")
	}
	other := testKey("other").Public().(ed25519.PublicKey)
	if _, err := Verify(other, tok, time.Unix(v.Now, 0)); err == nil {
		t.Fatal("a core-signed licence verified under a different key")
	}
}

func TestCoreRevocationListVerifies(t *testing.T) {
	v, pub := loadCoreVectors(t)
	list := v.Revocations.List
	dot := strings.LastIndexByte(list, '.')
	if !strings.HasPrefix(list, "mmrev1.") || dot < 0 {
		t.Fatalf("list is not mmrev1.<payload>.<sig>: %q", list)
	}
	sig, err := b64.DecodeString(list[dot+1:])
	if err != nil || !ed25519.Verify(pub, []byte(list[:dot]), sig) {
		t.Fatalf("revocation signature does not verify: %v", err)
	}
	payload, err := b64.DecodeString(list[len("mmrev1."):dot])
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		V    int      `json:"v"`
		Iat  int64    `json:"iat"`
		Subs []string `json:"subs"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || p.V != 1 || len(p.Subs) != 2 || p.Subs[0] != "pol_gone" {
		t.Fatalf("payload %s: %v", payload, err)
	}
	// Known-bad: the list's bytes never verify as a licence, and a licence's never as a list.
	if _, err := Verify(pub, list, time.Unix(v.Now, 0)); err == nil {
		t.Fatal("a revocation list verified as a licence")
	}
	licSig, _ := b64.DecodeString(v.Tokens["paid_pro"][strings.LastIndexByte(v.Tokens["paid_pro"], '.')+1:])
	if ed25519.Verify(pub, []byte(list[:dot]), licSig) {
		t.Fatal("a licence signature verified over a revocation list")
	}
}
