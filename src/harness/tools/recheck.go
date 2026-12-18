package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

var recheckDefinition = Definition{
	Name:        "recheck",
	Description: "Assess one earlier finding by its 1-based index in already_reported. Quote a previously inspected head line and explain why the trigger is fixed or persists. If uncertain, leave it unchecked and finish partial.",
	Schema: json.RawMessage(`{
        "type":"object",
        "properties":{
            "index":{"type":"integer","minimum":1},
            "status":{"type":"string","enum":["fixed","persists"]},
            "path":{"type":"string"},
            "line":{"type":"integer","minimum":1},
            "evidence":{"type":"string"},
            "reason":{"type":"string","maxLength":500}
        },
        "required":["index","status","path","line","evidence","reason"],
        "additionalProperties":false
    }`),
}

func (s *Session) recheck(arguments []byte) Result {
	var a struct {
		Index, Line                    int
		Status, Path, Evidence, Reason string
	}
	if err := DecodeStrict(arguments, &a); err != nil {
		return refuse("invalid recheck: %v", err)
	}
	if a.Index < 1 || a.Index > len(s.rechecks) {
		return refuse("unknown earlier finding index")
	}
	prior := &s.rechecks[a.Index-1]
	if prior.Status != "unverified" {
		return refuse("earlier finding %d already assessed", a.Index)
	}
	if a.Status != "fixed" && a.Status != "persists" {
		return refuse("status must be fixed or persists")
	}
	if strings.TrimSpace(a.Reason) == "" || len(a.Reason) > 500 {
		return refuse("explain the current behavior in 1 to 500 bytes")
	}
	if !s.reads[fileSide{a.Path, "head"}][a.Line] {
		return refuse("inspect the current head line before rechecking")
	}
	line, ok := s.source.HeadLine(a.Path, a.Line)
	if !ok || strings.TrimSpace(line) == "" || strings.TrimSpace(a.Evidence) != strings.TrimSpace(line) {
		return refuse("quote the inspected nonblank head line")
	}
	if a.Status == "persists" && strings.HasPrefix(prior.Previous, report.FixedPrefix) {
		a.Status = "regressed"
	}
	*prior = report.Recheck{Previous: prior.Previous, Status: a.Status, Path: a.Path, Line: a.Line, Evidence: line, Reason: a.Reason}
	s.write(Event{Type: "recheck", Recheck: prior})
	return Result{Text: fmt.Sprintf("earlier finding %d: %s", a.Index, a.Status)}
}
