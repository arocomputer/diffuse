package agents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DecodeStrict decodes untrusted JSON into target, rejecting unknown and duplicate
// keys, trailing documents and nesting deeper than 64 levels. Tool arguments and
// provider replies both pass through it before anything trusts their shape.
func DecodeStrict(data []byte, target any) error {
	if err := ValidJSON(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

// ValidJSON checks one JSON document for valid UTF-8, unique object keys (under the
// case folding encoding/json applies to struct fields, so "side", "SIDE" and "ſide"
// collide), bounded nesting and no trailing data. It accepts unknown fields, so a
// provider reply with extra fields passes while an ambiguous one does not.
func ValidJSON(data []byte) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("invalid JSON encoding")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 64 {
			return fmt.Errorf("JSON nesting exceeds limit")
		}
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, composite := token.(json.Delim)
		if !composite {
			return nil
		}
		if delim != '{' && delim != '[' {
			return fmt.Errorf("unexpected JSON delimiter")
		}
		keys := map[string]bool{}
		for decoder.More() {
			if delim == '{' {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				key = foldKey(key)
				if !ok || keys[key] {
					return fmt.Errorf("duplicate or invalid JSON key")
				}
				keys[key] = true
			}
			if err := walk(depth + 1); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	}
	if err := walk(0); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("trailing or invalid JSON")
	}
	return nil
}

// foldKey maps each rune to the smallest member of its Unicode simple-folding class,
// the equivalence encoding/json uses to match object keys to struct fields.
func foldKey(key string) string {
	return strings.Map(func(r rune) rune {
		smallest := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			smallest = min(smallest, f)
		}
		return smallest
	}, key)
}
