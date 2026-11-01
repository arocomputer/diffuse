// Package webhook delivers event notifications to subscriber endpoints.
package webhook

import (
	"bytes"
	"fmt"
	"net/http"
	"time"
)

// Options configures delivery. Zero values select the defaults.
type Options struct {
	// TimeoutSeconds bounds each delivery attempt; zero means 10 seconds.
	TimeoutSeconds int
	// Attempts is how many times to try a delivery; zero means 3.
	Attempts int
	// BackoffSeconds is the wait before the second attempt; it grows linearly after
	// that. Zero means 2 seconds.
	BackoffSeconds int
}

func (o Options) client() *http.Client {
	timeout := 10 * time.Second
	if o.TimeoutSeconds > 0 {
		timeout = time.Duration(o.TimeoutSeconds) * time.Second
	}
	return &http.Client{Timeout: timeout}
}

// backoff returns how long to wait after the given failed attempt (1-based).
func (o Options) backoff(attempt int) time.Duration {
	seconds := o.BackoffSeconds
	if seconds <= 0 {
		seconds = 2
	}
	return time.Duration(seconds * attempt)
}

// Deliver posts body to url, retrying failed attempts, and reports whether the
// subscriber accepted it.
func Deliver(url string, body []byte, o Options) error {
	attempts := o.Attempts
	if attempts <= 0 {
		attempts = 3
	}
	client := o.client()
	var last error
	for attempt := 1; attempt <= attempts; attempt++ {
		if attempt > 1 {
			time.Sleep(o.backoff(attempt - 1))
		}
		response, err := client.Post(url, "application/json", bytes.NewReader(body))
		if err != nil {
			last = err
			continue
		}
		response.Body.Close()
		if response.StatusCode < 300 {
			return nil
		}
		last = fmt.Errorf("webhook: %s answered %s", url, response.Status)
	}
	return last
}
