package edgar

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func readGz(t *testing.T, path string) []byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestCompanyLatestFilings reads recorded submissions JSON (HPE, a 10-K
// filer; Baidu, a 20-F filer) the way Company(cik).get_filings(form=...,
// amendments=False).latest(n) does.
func TestCompanyLatestFilings(t *testing.T) {
	hpe := readGz(t, "testdata/submissions/CIK0001645590.json.gz")
	bidu := readGz(t, "testdata/submissions/CIK0001329099.json.gz")
	var olderFetches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/submissions/CIK0001645590.json":
			w.Write(hpe)
		case "/submissions/CIK0001329099.json":
			w.Write(bidu)
		case "/submissions/CIK0001645590-submissions-001.json":
			olderFetches.Add(1)
			w.Write([]byte(`{"accessionNumber":["0001645590-19-000001","0001645590-16-000001"],
				"filingDate":["2019-06-01","2016-06-01"],"form":["S-8","S-8"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := testClient(srv.URL)
	ctx := context.Background()

	co, err := c.Company(ctx, 1645590)
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ Acc, Form, Date string }
	rows := func(fs []Filing) []row {
		var out []row
		for _, f := range fs {
			out = append(out, row{f.AccessionNo, f.Form, f.FilingDate.Format("2006-01-02")})
		}
		return out
	}
	tenK, err := co.LatestFilings(ctx, "10-K", 2)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]row{
		{"0001645590-25-000130", "10-K", "2025-12-18"},
		{"0001645590-24-000139", "10-K", "2024-12-19"},
	}, rows(tenK)); diff != "" {
		t.Errorf("10-K (-want +got):\n%s", diff)
	}
	tenQ, err := co.LatestFilings(ctx, "10-Q", 3)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]row{
		{"0001645590-26-000080", "10-Q", "2026-09-03"},
		{"0001645590-26-000055", "10-Q", "2026-06-02"},
		{"0001645590-26-000032", "10-Q", "2026-03-10"},
	}, rows(tenQ)); diff != "" {
		t.Errorf("10-Q (-want +got):\n%s", diff)
	}
	if n := olderFetches.Load(); n != 0 {
		t.Errorf("older pages fetched %d times while the recent index sufficed", n)
	}
	// Fewer than n in the recent index: the older pages are read once.
	s8, err := co.LatestFilings(ctx, "S-8", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if got := rows(s8); got[len(got)-1] != (row{"0001645590-16-000001", "S-8", "2016-06-01"}) {
		t.Errorf("oldest S-8 = %v", got[len(got)-1])
	}
	if _, err := co.LatestFilings(ctx, "S-3", 1000); err != nil {
		t.Fatal(err)
	}
	if n := olderFetches.Load(); n != 1 {
		t.Errorf("older pages fetched %d times, want 1", n)
	}

	baidu, err := c.Company(ctx, 1329099)
	if err != nil {
		t.Fatal(err)
	}
	none, err := baidu.LatestFilings(ctx, "10-K", 2)
	if err != nil || len(none) != 0 {
		t.Errorf("Baidu 10-K = %v, %v; want none", none, err)
	}
	twentyF, err := baidu.LatestFilings(ctx, "20-F", 2)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]row{
		{"0001193125-26-109289", "20-F", "2026-03-17"},
		{"0001193125-25-066199", "20-F", "2025-03-28"},
	}, rows(twentyF)); diff != "" {
		t.Errorf("20-F (-want +got):\n%s", diff)
	}

	if _, err := c.Company(ctx, 42); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("unknown CIK: err = %v", err)
	}
}

func TestExchangeListedCIKs(t *testing.T) {
	body := `{"fields":["cik","name","ticker","exchange"],"data":[
		[1045810,"NVIDIA CORP","NVDA","Nasdaq"],[320193,"Apple Inc.","AAPL","Nasdaq"],
		[1652044,"Alphabet Inc.","GOOGL","Nasdaq"],[1652044,"Alphabet Inc.","GOOG","Nasdaq"],
		["789019","Microsoft","MSFT","Nasdaq"],[null,"x","X",null]]}`
	got, err := parseExchangeListedCIKs([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]int{1045810, 320193, 1652044, 789019}, got); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}
