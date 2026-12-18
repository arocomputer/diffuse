package tools

import (
	"strings"
	"testing"
)

func TestBrowserRequiresOptInAndSessionOwnedRecordings(t *testing.T) {
	req, source := toolsChange()
	s := NewSession(source, req, nil, nil)
	reject(t, s, "browser", `{"path":"/","steps":[]}`, "disabled")
	req.Site = "http://127.0.0.1:8080"
	s = NewSession(source, req, nil, nil)
	reject(t, s, "browser", `{"path":"//example.org/","steps":[]}`, "relative")
	reject(t, s, "browser", `{"path":"/","steps":[{"action":"execute","target":"run","value":""}]}`, "click")
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":3}`)
	reject(t, s, "report", strings.TrimSuffix(finding, "}")+`,"recording":"forged.webm"}`, "from this review")
	if len(s.Report().Findings) != 0 {
		t.Fatal("accepted an unrelated recording")
	}
}
