// Package hooks accepts signed callbacks from the payment provider.
package hooks

import (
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
