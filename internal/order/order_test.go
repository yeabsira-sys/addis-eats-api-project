package order

import (
	"errors"
	"testing"

	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/menu"
)

func TestComputeTotalIntegerSantim(t *testing.T) {
	o := New("u1", "Bole", "0911223344", []menu.Dish{{PriceSantim: 18500}})
	total, err := o.ComputeTotal()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// subtotal 18500 + 5% service 925 + delivery 3000 = 22425
	if total != 22425 || o.TotalSantim != 22425 {
		t.Fatalf("got total %d, want 22425", total)
	}
}

func TestComputeTotalFreeDeliveryOverThreshold(t *testing.T) {
	o := New("u1", "Bole", "0911223344", []menu.Dish{{PriceSantim: 55000}})
	total, err := o.ComputeTotal()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 55000 + 2750 service, free delivery
	if total != 57750 {
		t.Fatalf("got total %d, want 57750", total)
	}
}

func TestComputeTotalEmptyOrder(t *testing.T) {
	o := New("u1", "Bole", "0911223344", nil)
	if _, err := o.ComputeTotal(); !errors.Is(err, ErrEmptyOrder) {
		t.Fatalf("got err %v, want ErrEmptyOrder", err)
	}
}

func TestTransitions(t *testing.T) {
	legal := []struct{ from, to Status }{
		{StatusPlaced, StatusPreparing},
		{StatusPlaced, StatusCancelled},
		{StatusPreparing, StatusDispatched},
		{StatusPreparing, StatusCancelled},
		{StatusDispatched, StatusDelivered},
	}
	for _, tc := range legal {
		if !isValidTransition(tc.from, tc.to) {
			t.Errorf("expected %s -> %s to be legal", tc.from, tc.to)
		}
	}
	illegal := []struct{ from, to Status }{
		{StatusPlaced, StatusDelivered},
		{StatusDispatched, StatusCancelled},
		{StatusDelivered, StatusCancelled},
		{StatusCancelled, StatusPlaced},
	}
	for _, tc := range illegal {
		if isValidTransition(tc.from, tc.to) {
			t.Errorf("expected %s -> %s to be illegal", tc.from, tc.to)
		}
	}
}

func TestStatusJSON(t *testing.T) {
	b, err := StatusDispatched.MarshalJSON()
	if err != nil || string(b) != `"dispatched"` {
		t.Fatalf("got %s, %v", b, err)
	}
	var s Status
	if err := s.UnmarshalJSON([]byte(`"preparing"`)); err != nil || s != StatusPreparing {
		t.Fatalf("got %v, %v", s, err)
	}
}
