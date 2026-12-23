package edgar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFrame(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/xbrl/frames/dei/EntityCommonStockSharesOutstanding/shares/CY2024Q3I.json" {
			t.Errorf("path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"taxonomy":"dei","tag":"EntityCommonStockSharesOutstanding","ccp":"CY2024Q3I","uom":"shares","pts":2,"data":[
			{"accn":"0000320193-24-000123","cik":320193,"entityName":"Apple Inc.","loc":"US-CA","end":"2024-10-18","val":15115823000},
			{"accn":"0001045810-24-000264","cik":1045810,"entityName":"NVIDIA CORP","loc":"US-CA","end":"2024-08-23","val":24530000000}]}`))
	}))
	defer srv.Close()
	got, err := testClient(srv.URL).Frame(context.Background(), "dei", "EntityCommonStockSharesOutstanding", "shares", "CY2024Q3I")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].CIK != 320193 || got[0].Value != 15115823000 || !got[0].End.Equal(time.Date(2024, 10, 18, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %+v", got)
	}
}

func TestInstantFrame(t *testing.T) {
	for day, want := range map[string]string{"2024-09-30": "CY2024Q3I", "2026-06-30": "CY2026Q2I", "2023-03-31": "CY2023Q1I", "2022-12-31": "CY2022Q4I"} {
		d, _ := time.Parse(time.DateOnly, day)
		if got := InstantFrame(d); got != want {
			t.Errorf("%s: %s, want %s", day, got, want)
		}
	}
}
