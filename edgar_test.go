package edgar

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// A form.idx excerpt in the SEC's fixed-width layout (recorded shape).
const formIdx = `Description:           Master Index of EDGAR Dissemination Feed by Form Type
Last Data Received:    September 17, 2026

Form Type   Company Name                                                  CIK         Date Filed  File Name
---------------------------------------------------------------------------------------------------------------------------------------------
13F-HR      BERKSHIRE HATHAWAY INC                                        1067983     2026-08-14  edgar/data/1067983/0000950123-26-008797.txt
13F-HR/A    SOME  MANAGER  LLC                                            1000001     2026-08-15  edgar/data/1000001/0001000001-26-000002.txt
13F-NT      NOTICE FILER                                                  1000002     2026-08-15  edgar/data/1000002/0001000002-26-000001.txt
4           Apple Inc.                                                    320193      2026-09-15  edgar/data/320193/0001140361-26-034567.txt
4           Newstead Jennifer                                             1780525     2026-09-15  edgar/data/1780525/0001140361-26-034567.txt
4/A         Apple Inc.                                                    320193      2026-09-16  edgar/data/320193/0001140361-26-034999.txt
4           Apple Inc.                                                    320193      2026-09-16  edgar/data/320193/0001140361-26-035000.txt
5           Apple Inc.                                                    320193      2026-09-16  edgar/data/320193/0001140361-26-035001.txt
`

func gz(t *testing.T, s string) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte(s)) //nolint:errcheck
	w.Close()
	return b.Bytes()
}

func testClient(url string) *Client {
	c := New("fwdstocks test-contact@example.com")
	c.baseURL = url
	c.dataURL = url
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func TestParseFormIndex(t *testing.T) {
	entries, err := ParseFormIndex([]byte(formIdx))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 8 {
		t.Fatalf("entries = %d, want 8", len(entries))
	}
	want := IndexEntry{Form: "13F-HR/A", Company: "SOME MANAGER LLC", CIK: 1000001,
		FilingDate: time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC), AccessionNo: "0001000001-26-000002"}
	if diff := cmp.Diff(want, entries[1]); diff != "" {
		t.Errorf("row (-want +got):\n%s", diff)
	}
}

func TestFilingsFiltersSortsAndSendsIdentity(t *testing.T) {
	var mu sync.Mutex
	var paths, agents []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		agents = append(agents, r.Header.Get("User-Agent"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-gzip")
		w.Write(gz(t, formIdx)) //nolint:errcheck
	}))
	defer srv.Close()
	c := testClient(srv.URL)

	got, err := c.Filings(context.Background(), []string{"4"},
		time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 16, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var accs []string
	for _, e := range got {
		accs = append(accs, e.Form+" "+e.AccessionNo)
	}
	// Newest date first; on a date, the priority form "4" before "4/A".
	want := []string{"4 0001140361-26-035000", "4/A 0001140361-26-034999", "4 0001140361-26-034567", "4 0001140361-26-034567"}
	if diff := cmp.Diff(want, accs); diff != "" {
		t.Errorf("filings (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"/Archives/edgar/full-index/2026/QTR3/form.gz"}, paths); diff != "" {
		t.Errorf("paths (-want +got):\n%s", diff)
	}
	if agents[0] != "fwdstocks test-contact@example.com" {
		t.Errorf("User-Agent = %q", agents[0])
	}

	// A window spanning quarters reads each quarter's index.
	paths = nil
	if _, err := c.Filings(context.Background(), []string{"13F-HR"},
		time.Date(2025, 12, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"/Archives/edgar/full-index/2025/QTR4/form.gz", "/Archives/edgar/full-index/2026/QTR1/form.gz"}, paths); diff != "" {
		t.Errorf("quarters (-want +got):\n%s", diff)
	}
}

func TestGetRetriesThrottlingThenSucceeds(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch calls {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Write([]byte("ok")) //nolint:errcheck
		}
	}))
	defer srv.Close()
	c := testClient(srv.URL)
	var waits []time.Duration
	c.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	body, err := c.get(context.Background(), "/x")
	if err != nil || string(body) != "ok" {
		t.Fatalf("get = %q, %v", body, err)
	}
	if diff := cmp.Diff([]time.Duration{time.Second, 2 * time.Second}, waits); diff != "" {
		t.Errorf("backoff (-want +got):\n%s", diff)
	}
}

func TestGetGivesUpAndMapsStatuses(t *testing.T) {
	status := http.StatusTooManyRequests
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	c := testClient(srv.URL)
	if _, err := c.get(context.Background(), "/x"); err == nil || !strings.Contains(err.Error(), "HTTP 429") {
		t.Errorf("persistent 429: %v", err)
	}
	status = http.StatusNotFound
	if _, err := c.get(context.Background(), "/x"); err == nil || !strings.Contains(err.Error(), ErrNotFound.Error()) {
		t.Errorf("404: %v", err)
	}
}

func TestStartOfQuarterIndexIsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	c := testClient(srv.URL)
	c.now = func() time.Time { return time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC) }
	got, err := c.Filings(context.Background(), []string{"4"}, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(got) != 0 {
		t.Errorf("start of quarter: %v, %v; want empty", got, err)
	}
	c.now = func() time.Time { return time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC) }
	if _, err := c.Filings(context.Background(), []string{"4"}, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Error("403 outside the quarter start was swallowed")
	}
}

func TestIsStartOfQuarter(t *testing.T) {
	for day, want := range map[string]bool{
		"2026-10-01": true, "2026-10-02": true, "2026-10-03": false, // Thu, Fri, Sat
		"2026-07-03": false, "2026-11-01": false,
		"2027-01-01": true, "2027-01-04": true, "2027-01-05": false, // Fri; next business day Mon
	} {
		d, _ := time.Parse(time.DateOnly, day)
		if got := isStartOfQuarter(d); got != want {
			t.Errorf("%s: %v, want %v", day, got, want)
		}
	}
}

const submissionText = `<SEC-DOCUMENT>0001067983-26-000001.txt : 20260814
<SEC-HEADER>0001067983-26-000001.hdr.sgml : 20260814
ACCESSION NUMBER:		0001067983-26-000001
</SEC-HEADER>
<DOCUMENT>
<TYPE>13F-HR
<SEQUENCE>1
<FILENAME>primary_doc.xml
<TEXT>
<XML>
<?xml version="1.0"?><edgarSubmission/>
</XML>
</TEXT>
</DOCUMENT>
<DOCUMENT>
<TYPE>INFORMATION TABLE
<SEQUENCE>2
<FILENAME>46994.xml
<DESCRIPTION>INFORMATION TABLE
<TEXT>
<XML>
<informationTable/>
</XML>
</TEXT>
</DOCUMENT>
</SEC-DOCUMENT>
`

func TestSubmission(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Archives/edgar/data/1067983/0001067983-26-000001.txt" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(submissionText)) //nolint:errcheck
	}))
	defer srv.Close()
	sub, err := testClient(srv.URL).Submission(context.Background(), 1067983, "0001067983-26-000001")
	if err != nil {
		t.Fatal(err)
	}
	if got := sub.PrimaryXML(); got != `<?xml version="1.0"?><edgarSubmission/>` {
		t.Errorf("primary = %q", got)
	}
	table, ok := sub.Find("INFORMATION TABLE", ".xml")
	if !ok || table.Content != "<informationTable/>" || table.Description != "INFORMATION TABLE" || table.Sequence != "2" {
		t.Errorf("information table = %+v, %v", table, ok)
	}
	if _, ok := sub.Find("EX-99", ".xml"); ok {
		t.Error("found a document that is not there")
	}
}

func TestPrimaryXMLOfAPaperFilingIsEmpty(t *testing.T) {
	sub, err := ParseSubmission("x", "<DOCUMENT>\n<TYPE>4\n<SEQUENCE>1\n<FILENAME>form4.txt\n<TEXT>\npaper\n</TEXT>\n</DOCUMENT>")
	if err != nil || sub.PrimaryXML() != "" {
		t.Errorf("paper filing: %q, %v", sub.PrimaryXML(), err)
	}
	if _, err := ParseSubmission("x", "<DOCUMENT>\n<TYPE>4\n"); err == nil {
		t.Error("truncated submission accepted")
	}
}

func TestTokenBucketPacesToTheRate(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := newTokenBucket(10, func() time.Time { return now })
	for i := 0; i < 10; i++ {
		if d := b.reserve(); d != 0 {
			t.Fatalf("burst request %d waited %v", i, d)
		}
	}
	if d := b.reserve(); d != 100*time.Millisecond {
		t.Errorf("11th request waits %v, want 100ms", d)
	}
	now = now.Add(time.Second)
	if d := b.reserve(); d != 0 {
		t.Errorf("after a second: waits %v", d)
	}
}
