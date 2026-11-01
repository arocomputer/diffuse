package agents

import (
	"strings"
	"testing"
)

func TestValidJSONRejectsCaseAliasesNestingAndTrailingData(t *testing.T) {
	for _, document := range []string{`{"path":"code.go","Path":"other"}`, `{"side":"head","ſide":"base"}`, `{"k":1,"K":2}`, `{"a":1} {}`, strings.Repeat("[", 66) + strings.Repeat("]", 66), "\xff"} {
		if err := ValidJSON([]byte(document)); err == nil {
			t.Fatalf("accepted %q", document)
		}
	}
	if err := ValidJSON([]byte(`{"known":1,"unknown":[{"deep":true}]}`)); err != nil {
		t.Fatal("unknown fields must pass validation alone:", err)
	}
	var target struct {
		Known int `json:"known"`
	}
	if err := DecodeStrict([]byte(`{"known":1,"unknown":2}`), &target); err == nil {
		t.Fatal("strict decoding accepted an unknown field")
	}
}
