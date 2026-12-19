package harness

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestNavigationBudgetIncludesEscapedDescriptions(t *testing.T) {
	r := report.Request{}
	for i := range 100 {
		r.ContextFiles = append(r.ContextFiles, report.ContextFile{Path: fmt.Sprintf("contract-%d.md", i), Description: strings.Repeat("<&", 10)})
	}
	got := navigation(t.Context(), capture.NewSource(capture.Snapshot{}), r)
	_, data, _ := strings.Cut(got, ": ")
	if !json.Valid([]byte(data)) || len(got) > 3072 || !strings.Contains(got, "contract-0.md") || strings.Contains(got, "contract-99.md") {
		t.Fatalf("invalid navigation budget: %d bytes", len(got))
	}
}
