// Package latency aggregates request latencies for the service health page.
package latency

// Stats accumulates request outcomes. The zero value is ready to use; it is not safe
// for concurrent use.
type Stats struct {
	count       int64
	errors      int64
	totalMillis int64
}

// Add records one request.
func (s *Stats) Add(millis int64, failed bool) {
	s.count++
	s.totalMillis += millis
	if failed {
		s.errors++
	}
}
