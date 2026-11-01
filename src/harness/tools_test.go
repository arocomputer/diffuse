package harness

import (
	"context"
	"strings"
	"testing"
)

func TestToolArgumentsRejectAmbiguousJSONAndHostCapabilities(t *testing.T) {
	_, source := reviewInput()
	for _, args := range []string{`{"side":"head","path":"code.go","path":"other","start":1,"count":1}`, `{"side":"head","path":"code.go","start":1,"count":1,"shell":"anything"}`, `{"side":"head","path":"code.go","start":1,"count":1} {}`, `{"side":"head","path":"../code.go","start":1,"count":1}`, `{"side":"head","path":"code.go","start":1,"count":201}`} {
		if output := executeTool(context.Background(), source, "read", args); !strings.Contains(output, `"error"`) {
			t.Fatal("accepted unsafe or ambiguous read", output)
		}
	}
	for _, document := range []string{`{"path":"code.go","Path":"other"}`, `{"side":"head","\u017fide":"base"}`, `{"k":1,"\u212a":2}`} {
		if err := uniqueJSON([]byte(document)); err == nil {
			t.Fatal("case alias overwrote a JSON field", document)
		}
	}
	if output := executeTool(context.Background(), source, "shell", `{}`); !strings.Contains(output, "unsupported tool") {
		t.Fatal("host tool was available")
	}
	if err := uniqueJSON([]byte(strings.Repeat("[", 66) + strings.Repeat("]", 66))); err == nil {
		t.Fatal("unbounded nesting accepted")
	}
}
