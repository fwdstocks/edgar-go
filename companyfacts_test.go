package edgar

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

const factsDoc = `{"cik":320193,"entityName":"Apple Inc.","facts":{
 "dei":{"EntityCommonStockSharesOutstanding":{"label":"Shares","description":"d","units":{"shares":[
   {"end":"2024-10-18","val":15115823000,"accn":"0000320193-24-000123","fy":2024,"fp":"FY","form":"10-K","filed":"2024-11-01","frame":"CY2024Q3I"}]}}},
 "us-gaap":{"NetIncomeLoss":{"label":"Net Income (Loss)","units":{"USD":[
   {"start":"2023-10-01","end":"2024-09-28","val":93736000000,"accn":"a","fy":2024,"fp":"FY","form":"10-K","filed":"2024-11-01"},
   {"start":"2023-10-01","end":"2024-09-28","val":null,"accn":"b","fy":null,"fp":null,"form":"10-K","filed":"2024-11-01"}]}},
  "EarningsPerShareBasic":{"label":null,"units":{"USD/shares":[{"start":"2023-10-01","end":"2024-09-28","val":6.11,"accn":"a","fy":2024,"fp":"FY","form":"10-K","filed":"bad"}]}}}}}`

func TestParseCompanyFactsKeepsDocumentOrder(t *testing.T) {
	cf, err := ParseCompanyFacts([]byte(factsDoc))
	if err != nil {
		t.Fatal(err)
	}
	d := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
	want := &CompanyFacts{CIK: 320193, EntityName: "Apple Inc.", Facts: []Fact{
		{Taxonomy: "dei", Concept: "EntityCommonStockSharesOutstanding", Label: "Shares", Description: "d", Unit: "shares",
			Value: "15115823000", End: d("2024-10-18"), Filed: d("2024-11-01"), Accession: "0000320193-24-000123",
			FiscalYear: 2024, HasFiscalYear: true, FiscalPeriod: "FY", Form: "10-K", Frame: "CY2024Q3I"},
		{Taxonomy: "us-gaap", Concept: "NetIncomeLoss", Label: "Net Income (Loss)", Unit: "USD", Value: "93736000000",
			Start: d("2023-10-01"), End: d("2024-09-28"), Filed: d("2024-11-01"), Accession: "a", FiscalYear: 2024,
			HasFiscalYear: true, FiscalPeriod: "FY", Form: "10-K"},
		// the null value is dropped; an unparseable date reads as zero
		{Taxonomy: "us-gaap", Concept: "EarningsPerShareBasic", Unit: "USD/shares", Value: "6.11",
			Start: d("2023-10-01"), End: d("2024-09-28"), Accession: "a", FiscalYear: 2024, HasFiscalYear: true,
			FiscalPeriod: "FY", Form: "10-K"},
	}}
	if diff := cmp.Diff(want, cf); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

func TestCompanyFactsFetch(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/api/xbrl/companyfacts/CIK0000000042.json" {
			http.NotFound(w, r)
			return
		}
		f, _ := os.Open(filepath.Join("testdata", "companyfacts", "ABEV.json.gz"))
		defer f.Close()
		zr, _ := gzip.NewReader(f)
		io.Copy(w, zr) //nolint:errcheck
	}))
	defer srv.Close()
	c := testClient(srv.URL)
	cf, err := c.CompanyFacts(context.Background(), 1565025)
	if err != nil || cf.CIK != 1565025 || len(cf.Facts) == 0 {
		t.Fatalf("%v %v", err, cf)
	}
	if _, err := c.CompanyFacts(context.Background(), 42); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404: %v", err)
	}
	if paths[0] != "/api/xbrl/companyfacts/CIK0001565025.json" {
		t.Errorf("path %s", paths[0])
	}
}

// Newer filers' feeds carry the CIK as a zero-padded string; the whole
// feed was rejected for it (2,432 US stocks failed the 2026-09-30 re-index).
func TestParseCompanyFactsCIKAsNumberOrString(t *testing.T) {
	for name, cik := range map[string]string{"number": `1991792`, "string": `"0001991792"`} {
		t.Run(name, func(t *testing.T) {
			cf, err := ParseCompanyFacts([]byte(`{"cik": ` + cik + `, "entityName": "CG Oncology, Inc.", "facts": {}}`))
			if err != nil {
				t.Fatal(err)
			}
			if cf.CIK != 1991792 || cf.EntityName != "CG Oncology, Inc." {
				t.Errorf("got %+v", cf)
			}
		})
	}
	if _, err := ParseCompanyFacts([]byte(`{"cik": "abc", "facts": {}}`)); err == nil {
		t.Error("accepted a CIK that is not a number")
	}
}
