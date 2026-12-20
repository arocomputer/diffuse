package sessions

import (
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func BenchmarkHistory(b *testing.B) {
	s := Store{dir: b.TempDir()}
	r := result(report.Completed, 1)
	const id = "0123456789abcdef"
	window := make([]capture.DiffLine, 200)
	for i := range window {
		window[i].Text = strings.Repeat("source ", 100)
	}
	record := Record{ID: id, State: Completed, Result: &r, Excerpts: capture.Excerpts{"example.go": {1: window}}}
	if err := s.write(record); err != nil {
		b.Fatal(err)
	}
	for name, read := range map[string]func(string) (Record, error){"full": s.read, "metadata": s.metadata} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				got, err := read(id)
				if err != nil || got.Result.Report.IssueCount() != 1 {
					b.Fatal(err)
				}
			}
		})
	}
}
