package licence

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// RevocationPrefix tags a signed revocation list. The signature covers the
// ASCII bytes "mmrev1.<b64url payload>", so it can never verify as a licence
// (different prefix) or a release (different domain tag) and back.
const RevocationPrefix = "mmrev1."

var ErrRevocation = errors.New("revocations: malformed or unsigned list")

// Revocations is the payload of a revocation list.
type Revocations struct {
	V    int      `json:"v"`
	Iat  int64    `json:"iat"`
	Subs []string `json:"subs"`
}

func (r Revocations) Has(sub string) bool {
	for _, s := range r.Subs {
		if s == sub {
			return true
		}
	}
	return false
}

func SignRevocations(priv ed25519.PrivateKey, iat int64, subs []string) (string, error) {
	if iat <= 0 || len(subs) == 0 {
		return "", fmt.Errorf("%w: need iat and at least one sub", ErrRevocation)
	}
	sorted := append([]string(nil), subs...)
	sort.Strings(sorted)
	body, err := json.Marshal(Revocations{V: 1, Iat: iat, Subs: sorted})
	if err != nil {
		return "", fmt.Errorf("revocations: marshal: %w", err)
	}
	signed := RevocationPrefix + b64.EncodeToString(body)
	return signed + "." + b64.EncodeToString(ed25519.Sign(priv, []byte(signed))), nil
}

func VerifyRevocations(pub ed25519.PublicKey, list string) (Revocations, error) {
	var r Revocations
	list = strings.TrimSpace(list)
	dot := strings.LastIndexByte(list, '.')
	if !strings.HasPrefix(list, RevocationPrefix) || dot <= len(RevocationPrefix) || len(pub) != ed25519.PublicKeySize {
		return r, ErrRevocation
	}
	sig, err := b64.DecodeString(list[dot+1:])
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, []byte(list[:dot]), sig) {
		return r, ErrRevocation
	}
	body, err := b64.DecodeString(list[len(RevocationPrefix):dot])
	if err != nil {
		return r, ErrRevocation
	}
	if err := json.Unmarshal(body, &r); err != nil || r.V != 1 || r.Iat <= 0 {
		return Revocations{}, ErrRevocation
	}
	return r, nil
}
