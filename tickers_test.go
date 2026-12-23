package edgar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// testdata/company_tickers.json is the first 12 entries of the SEC file as
// fetched on 2026-09-23 (SEC's own formatting).
func TestCompanyTickersKeepsFileOrder(t *testing.T) {
	fixture, err := os.ReadFile("testdata/company_tickers.json")
	if err != nil {
		t.Fatal(err)
	}
	var gotPath, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotUA = r.URL.Path, r.Header.Get("User-Agent")
		w.Write(fixture) //nolint:errcheck
	}))
	defer srv.Close()
	c := New("ops@example.com")
	c.baseURL = srv.URL

	got, err := c.CompanyTickers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/files/company_tickers.json" || gotUA != "ops@example.com" {
		t.Errorf("request = %s (UA %q)", gotPath, gotUA)
	}
	var tickers []string
	for _, e := range got {
		tickers = append(tickers, e.Ticker)
	}
	want := []string{"NVDA", "AAPL", "GOOGL", "MSFT", "AMZN", "META", "AVGO", "TSLA", "MU", "BRK-B", "LLY", "AMD"}
	if d := cmp.Diff(want, tickers); d != "" {
		t.Errorf("order (-want +got):\n%s", d)
	}
	if got[0] != (CompanyTicker{CIK: 1045810, Ticker: "NVDA", Title: "NVIDIA CORP"}) {
		t.Errorf("first entry = %+v", got[0])
	}
	if _, err := parseCompanyTickers([]byte(`[1]`)); err == nil {
		t.Error("a non-object body must fail")
	}
}
