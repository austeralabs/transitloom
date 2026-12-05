// Package ids makes and checks the UUIDs used as primary keys. They are UUIDv7, so new rows sort by time.
package ids

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
)

var pattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// New returns a UUIDv7 in its canonical lower-case text form.
func New() string {
	var b [16]byte
	if _, err := rand.Read(b[6:]); err != nil {
		panic(err)
	}
	ms := uint64(time.Now().UnixMilli())
	for i := 0; i < 6; i++ {
		b[i] = byte(ms >> (40 - 8*i))
	}
	b[6] = 0x70 | (b[6] & 0x0f)
	b[8] = 0x80 | (b[8] & 0x3f)
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Valid reports whether s is a UUID; handlers check path values with it before they reach SQL.
func Valid(s string) bool { return pattern.MatchString(s) }

// Normal lower-cases a valid UUID, so map keys and comparisons agree with what PostgreSQL returns.
func Normal(s string) string { return strings.ToLower(s) }
