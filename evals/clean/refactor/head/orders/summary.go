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

// add counts one order into the summary; a cancelled order changes nothing.
func (s *Summary) add(o Order) {
	if o.Status == Cancelled {
		return
	}
	s.Count++
	s.TotalCents += o.AmountCents
	if o.AmountCents > s.LargestCents {
		s.LargestCents = o.AmountCents
	}
}

// Summarize totals all orders.
func Summarize(orders []Order) Summary {
	var s Summary
	for _, o := range orders {
		s.add(o)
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
		s.add(o)
		result[o.Customer] = s
	}
	return result
}
