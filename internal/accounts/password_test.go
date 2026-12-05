package accounts

import (
	"strings"
	"testing"
)

func TestPasswordRoundTrip(t *testing.T) {
	stored := hashPassword("uzun-bir-sifre")
	if !strings.HasPrefix(stored, "pbkdf2-sha256$600000$") || strings.Count(stored, "$") != 3 {
		t.Fatalf("stored form %q", stored)
	}
	if !verifyPassword(stored, "uzun-bir-sifre") {
		t.Fatal("the right password does not verify")
	}
	if verifyPassword(stored, "uzun-bir-sifre ") || verifyPassword(stored, "") {
		t.Fatal("a wrong password verifies")
	}
	if hashPassword("uzun-bir-sifre") == stored {
		t.Fatal("two hashes of one password match: the salt is not random")
	}
	for _, bad := range []string{"", "plain", "pbkdf2-sha256$x$AAAA$AAAA", "md5$1$AAAA$AAAA"} {
		if verifyPassword(bad, "anything") {
			t.Fatalf("malformed hash %q verifies", bad)
		}
	}
}

func TestRandomPasswordIsLongEnough(t *testing.T) {
	a, b := randomPassword(), randomPassword()
	if len(a) < 16 || a == b {
		t.Fatalf("generated passwords %q %q", a, b)
	}
}
