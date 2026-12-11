package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/pbkdf2"
)

// HashPassword returns a bcrypt hash, stored as "bcrypt$<hash>" so it sits
// beside Django's "algorithm$..." hashes in auth_user.password.
func HashPassword(pw string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return "bcrypt$" + string(h), nil
}

// CheckPassword verifies pw against a stored hash: ours (bcrypt$...) or
// Django's default pbkdf2_sha256$<iterations>$<salt>$<hash>, so users moved
// over from the Django database can still sign in. upgrade is true when the
// hash should be replaced with a bcrypt one.
func CheckPassword(stored, pw string) (ok, upgrade bool) {
	switch {
	case strings.HasPrefix(stored, "bcrypt$"):
		return bcrypt.CompareHashAndPassword([]byte(stored[len("bcrypt$"):]), []byte(pw)) == nil, false
	case strings.HasPrefix(stored, "pbkdf2_sha256$"):
		parts := strings.SplitN(stored, "$", 4)
		if len(parts) != 4 {
			return false, false
		}
		iter, err := strconv.Atoi(parts[1])
		if err != nil || iter < 1 {
			return false, false
		}
		want, err := base64.StdEncoding.DecodeString(parts[3])
		if err != nil {
			return false, false
		}
		got := pbkdf2.Key([]byte(pw), []byte(parts[2]), iter, len(want), sha256.New)
		ok := subtle.ConstantTimeCompare(got, want) == 1
		return ok, ok
	}
	return false, false
}
