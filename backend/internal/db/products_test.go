package db

import "testing"

func TestPriceOrAvailabilityChanged(t *testing.T) {
	tests := []struct {
		name             string
		hasPrevious      bool
		previousPrice    float64
		previousCurrency string
		previousInStock  bool
		price            float64
		currency         string
		inStock          bool
		want             bool
	}{
		{name: "first observation", price: 10, currency: "USD", inStock: true, want: true},
		{name: "unchanged observation", hasPrevious: true, previousPrice: 10, previousCurrency: "USD", previousInStock: true, price: 10, currency: "USD", inStock: true, want: false},
		{name: "price changed", hasPrevious: true, previousPrice: 10, previousCurrency: "USD", previousInStock: true, price: 9, currency: "USD", inStock: true, want: true},
		{name: "currency changed", hasPrevious: true, previousPrice: 10, previousCurrency: "USD", previousInStock: true, price: 10, currency: "EUR", inStock: true, want: true},
		{name: "availability changed", hasPrevious: true, previousPrice: 10, previousCurrency: "USD", previousInStock: false, price: 10, currency: "USD", inStock: true, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := priceOrAvailabilityChanged(tt.hasPrevious, tt.previousPrice, tt.previousCurrency, tt.previousInStock, tt.price, tt.currency, tt.inStock)
			if got != tt.want {
				t.Fatalf("priceOrAvailabilityChanged() = %v, want %v", got, tt.want)
			}
		})
	}
}
