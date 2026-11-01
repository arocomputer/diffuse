// Package lookup resolves customer records from the billing backend.
package lookup

import (
	"context"
	"errors"
)

// Record is a customer's billing record.
type Record struct {
	CustomerID string
	Plan       string
}

// Backend is the billing system. Fetch ignores cancellation and can take seconds.
type Backend interface {
	Fetch(customerID string) (Record, error)
}

// ErrNotFound reports that the backend has no record for the customer.
var ErrNotFound = errors.New("lookup: customer not found")

type result struct {
	record Record
	err    error
}

// Find fetches a customer's record, giving up when ctx is done. It is called once per
// incoming request.
func Find(ctx context.Context, backend Backend, customerID string) (Record, error) {
	if customerID == "" {
		return Record{}, ErrNotFound
	}
	results := make(chan result)
	go func() {
		record, err := backend.Fetch(customerID)
		results <- result{record, err}
	}()
	select {
	case r := <-results:
		return r.record, r.err
	case <-ctx.Done():
		return Record{}, ctx.Err()
	}
}
