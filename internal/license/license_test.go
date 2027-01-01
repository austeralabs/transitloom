package license

import (
	"crypto/ed25519"
	"strings"
	"testing"
	"time"
)

func TestIssueAndVerify(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	seed[0] = 1
	key := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	p := Payload{Organization: "Örnekşehir", Email: "a@b.org", IssuedAt: time.Unix(0, 0).UTC(), ExpiresAt: time.Unix(1e9, 0).UTC()}

	token, err := Issue(seed, p)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := verify(key, token)
	if !ok || got != p {
		t.Fatalf("verify = %v %v", got, ok)
	}
	body, sig, _ := strings.Cut(token, ".")
	for _, bad := range []string{"", "x", body + ".", body + "." + sig[:len(sig)-2] + "AA", "e30." + sig} {
		if _, ok := verify(key, bad); ok {
			t.Errorf("%q verified", bad)
		}
	}
	// The production key must not accept a token signed with another key.
	if _, ok := Verify(token); ok {
		t.Error("foreign token verified with the production key")
	}
}
