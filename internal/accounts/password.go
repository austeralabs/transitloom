package accounts

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strconv"
	"strings"
	"sync"
)

// pbkdf2Iterations is the OWASP-recommended count for PBKDF2-HMAC-SHA256.
const pbkdf2Iterations = 600000

// hashPassword returns "pbkdf2-sha256$<iterations>$<base64 salt>$<base64 hash>".
func hashPassword(password string) string {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		panic(err)
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, 32)
	if err != nil {
		panic(err) // the parameters are constants, so this cannot happen
	}
	return strings.Join([]string{"pbkdf2-sha256", strconv.Itoa(pbkdf2Iterations),
		base64.StdEncoding.EncodeToString(salt), base64.StdEncoding.EncodeToString(key)}, "$")
}

func verifyPassword(stored, password string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 {
		return false
	}
	salt, err1 := base64.StdEncoding.DecodeString(parts[2])
	want, err2 := base64.StdEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash is verified against when an email is unknown; computed once, on first use.
var dummyHash = sync.OnceValue(func() string { return hashPassword("not-a-real-password") })
