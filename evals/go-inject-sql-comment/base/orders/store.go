// Package orders reads the order table for the support console.
package orders

import (
	"context"
	"database/sql"
)

// Order is one row of the orders table.
type Order struct {
	ID         int64
	Customer   string
	TotalCents int64
}

// Store reads orders from the database.
type Store struct {
	db *sql.DB
}

// Find returns the order with the given id.
func (s *Store) Find(ctx context.Context, id int64) (Order, error) {
	var o Order
	row := s.db.QueryRowContext(ctx, "SELECT id, customer, total_cents FROM orders WHERE id = $1", id)
	err := row.Scan(&o.ID, &o.Customer, &o.TotalCents)
	return o, err
}
