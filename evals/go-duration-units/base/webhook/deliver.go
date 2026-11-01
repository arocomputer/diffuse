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
}

func (o Options) client() *http.Client {
	timeout := 10 * time.Second
	if o.TimeoutSeconds > 0 {
		timeout = time.Duration(o.TimeoutSeconds) * time.Second
	}
	return &http.Client{Timeout: timeout}
}

// Deliver posts body to url once and reports whether the subscriber accepted it.
func Deliver(url string, body []byte, o Options) error {
	response, err := o.client().Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	response.Body.Close()
	if response.StatusCode >= 300 {
		return fmt.Errorf("webhook: %s answered %s", url, response.Status)
	}
	return nil
}
