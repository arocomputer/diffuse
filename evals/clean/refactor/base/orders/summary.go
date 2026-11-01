// Package orders summarizes order history for the account dashboard.
package orders

// Status is an order's lifecycle state.
type Status int

const (
	Pending Status = iota
	Paid
	Cancelled
)

// Order is one customer order. Amounts are in cents.
type Order struct {
	Customer    string
	AmountCents int64
	Status      Status
}

// Summary totals a set of orders, ignoring cancelled ones.
type Summary struct {
	Count        int
	TotalCents   int64
	LargestCents int64
}

// Summarize totals all orders.
func Summarize(orders []Order) Summary {
	var s Summary
	for _, o := range orders {
		if o.Status == Cancelled {
			continue
		}
		s.Count++
		s.TotalCents += o.AmountCents
		if o.AmountCents > s.LargestCents {
			s.LargestCents = o.AmountCents
		}
	}
	return s
}

// ByCustomer totals orders per customer. Customers with only cancelled orders are absent.
func ByCustomer(orders []Order) map[string]Summary {
	result := map[string]Summary{}
	for _, o := range orders {
		if o.Status == Cancelled {
			continue
		}
		s := result[o.Customer]
		s.Count++
		s.TotalCents += o.AmountCents
		if o.AmountCents > s.LargestCents {
			s.LargestCents = o.AmountCents
		}
		result[o.Customer] = s
	}
	return result
}
