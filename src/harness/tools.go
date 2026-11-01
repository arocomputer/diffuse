package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/arocomputer/diffuse/src/workspace"
)

const toolSchema = `[
 {"type":"function","function":{"name":"read","description":"Read captured source, up to 200 complete lines and 64 KiB. No live files. Check truncated and paginate.","parameters":{"type":"object","properties":{"side":{"type":"string","enum":["base","head"]},"path":{"type":"string"},"start":{"type":"integer","minimum":1},"count":{"type":"integer","minimum":1,"maximum":200}},"required":["side","path","start","count"],"additionalProperties":false},"strict":true}},
 {"type":"function","function":{"name":"search","description":"Literal case-sensitive search in captured text, up to 50 matches and 64 KiB. path_prefix may be empty. Check truncated.","parameters":{"type":"object","properties":{"side":{"type":"string","enum":["base","head"]},"query":{"type":"string"},"path_prefix":{"type":"string"}},"required":["side","query","path_prefix"],"additionalProperties":false},"strict":true}}
]`

// executeTool validates untrusted arguments; no tool resolves a host path or shell.
func executeTool(ctx context.Context, source *workspace.Source, name, arguments string) string {
	var result workspace.ReadResult
	var err error
	if len(arguments) > 8192 {
		return `{"error":"tool arguments exceed byte limit"}`
	}
	switch name {
	case "read":
		var args struct {
			Side  string `json:"side"`
			Path  string `json:"path"`
			Start int    `json:"start"`
			Count int    `json:"count"`
		}
		err = decodeStrict([]byte(arguments), &args)
		if err == nil {
			result, err = source.Read(ctx, args.Side, args.Path, args.Start, args.Count)
		} else {
			err = fmt.Errorf("invalid read arguments")
		}
	case "search":
		var args struct {
			Side   string `json:"side"`
			Query  string `json:"query"`
			Prefix string `json:"path_prefix"`
		}
		err = decodeStrict([]byte(arguments), &args)
		if err == nil {
			result, err = source.Search(ctx, args.Side, args.Query, args.Prefix)
		} else {
			err = fmt.Errorf("invalid search arguments")
		}
	default:
		err = fmt.Errorf("unsupported tool; only read and search are available")
	}
	if err != nil {
		data, _ := json.Marshal(map[string]string{"error": err.Error()})
		return string(data)
	}
	data, _ := json.Marshal(result)
	return string(data)
}

// decodeStrict rejects unknown/duplicate fields, trailing documents and deep JSON.
func decodeStrict(data []byte, target any) error {
	if err := uniqueJSON(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

// uniqueJSON validates object-key uniqueness before Go's last-key-wins decoding.
func uniqueJSON(data []byte) error {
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
				// Go struct decoding folds key case; aliases must not overwrite a prior key.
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
// the equivalence encoding/json uses to match object keys to struct fields
// (so "side", "SIDE" and "\u017fide" collide).
func foldKey(key string) string {
	return strings.Map(func(r rune) rune {
		smallest := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			smallest = min(smallest, f)
		}
		return smallest
	}, key)
}
