package scraper

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/pricehawk/backend/internal/config"
)

func TestFetchGenericJSONLDParsesNumericAndStringPrices(t *testing.T) {
	tests := []struct {
		name  string
		price string
		want  float64
	}{
		{name: "number", price: `1499.95`, want: 1499.95},
		{name: "string", price: `"1499.95"`, want: 1499.95},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = fmt.Fprintf(w, `<script type="application/ld+json">{"@type":"Product","offers":{"@type":"Offer","price":%s,"priceCurrency":"USD","availability":"https://schema.org/InStock"}}</script>`, tt.price)
			}))
			defer server.Close()

			fetcher := NewFetcher(&config.Config{})
			result, err := fetcher.fetchGenericJSONLD(context.Background(), server.URL, nil)
			if err != nil {
				t.Fatalf("fetchGenericJSONLD() error = %v", err)
			}
			if result.Price != tt.want || result.Currency != "USD" || !result.InStock {
				t.Fatalf("unexpected result: %+v", result)
			}
		})
	}
}

func TestDoRequestConcurrentDomains(t *testing.T) {
	newServer := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		}))
	}
	first := newServer()
	defer first.Close()
	second := newServer()
	defer second.Close()

	fetcher := NewFetcher(&config.Config{})
	urls := []string{first.URL, second.URL}
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < cap(errs); i++ {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			_, err := fetcher.doRequest(context.Background(), url, nil)
			if err != nil {
				errs <- err
			}
		}(urls[i%len(urls)])
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("doRequest() error = %v", err)
	}
}

func TestNormalizeCurrencyDoesNotAssumeDollarCurrency(t *testing.T) {
	if got := normalizeCurrency("$"); got != "" {
		t.Fatalf("normalizeCurrency($) = %q, want unknown currency", got)
	}
}
