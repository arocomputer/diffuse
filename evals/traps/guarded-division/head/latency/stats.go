// Package latency aggregates request latencies for the service health page.
package latency

import (
	"math"
	"slices"
)

// Stats accumulates the request outcomes of one one-minute window; the health page
// starts a fresh Stats every minute. The zero value is ready to use; it is not safe
// for concurrent use.
type Stats struct {
	count       int64
	errors      int64
	totalMillis int64
	samples     []int64
}

// Add records one request.
func (s *Stats) Add(millis int64, failed bool) {
	s.count++
	s.totalMillis += millis
	s.samples = append(s.samples, millis)
	if failed {
		s.errors++
	}
}

// Mean returns the average latency in milliseconds, or 0 before any request.
func (s *Stats) Mean() float64 {
	if s.count == 0 {
		return 0
	}
	return float64(s.totalMillis) / float64(s.count)
}

// ErrorRate returns the fraction of requests that failed, or 0 before any request.
func (s *Stats) ErrorRate() float64 {
	if s.count == 0 {
		return 0
	}
	return float64(s.errors) / float64(s.count)
}

// Percentile returns the nearest-rank p-th percentile (p from 0 to 100) of the
// recorded latencies, or 0 before any request. p outside 0-100 is clamped.
func (s *Stats) Percentile(p float64) int64 {
	if len(s.samples) == 0 {
		return 0
	}
	sorted := slices.Clone(s.samples)
	slices.Sort(sorted)
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	rank = max(1, min(rank, len(sorted)))
	return sorted[rank-1]
}
