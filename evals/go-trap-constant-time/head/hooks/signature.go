// Package hooks accepts signed callbacks from the payment provider.
package hooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
)

// SignatureHeader carries "sha256=" followed by the hex HMAC-SHA256 of the body.
const SignatureHeader = "X-Signature"

// ErrUnsigned reports a callback without a usable signature header.
var ErrUnsigned = errors.New("hooks: missing or malformed signature")

// parseSignature returns the hex digest from a SignatureHeader value.
func parseSignature(header string) (string, error) {
	digest, ok := strings.CutPrefix(header, "sha256=")
	if !ok || digest == "" {
		return "", ErrUnsigned
	}
	return digest, nil
}

// Verify reports whether header carries the HMAC-SHA256 of body under secret. An empty
// secret verifies nothing, since anyone can compute a signature with it.
func Verify(secret, body []byte, header string) bool {
	if len(secret) == 0 {
		return false
	}
	digest, err := parseSignature(header)
	if err != nil {
		return false
	}
	given, err := hex.DecodeString(digest)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body) // a hash.Hash Write never returns an error
	return subtle.ConstantTimeCompare(given, mac.Sum(nil)) == 1
}
