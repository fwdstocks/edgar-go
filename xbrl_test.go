package edgar

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestXBRLInstanceSelection(t *testing.T) {
	doc := func(seq, typ, name, content string) string {
		return "<DOCUMENT>\n<TYPE>" + typ + "\n<SEQUENCE>" + seq + "\n<FILENAME>" + name +
			"\n<TEXT>\n" + content + "\n</TEXT>\n</DOCUMENT>\n"
	}
	xbrlDoc := `<?xml version="1.0"?><xbrl xmlns="http://www.xbrl.org/2003/instance"></xbrl>`
	tests := []struct {
		name string
		text string
		want string
	}{
		{"inline filing: the extracted _htm.xml", doc("1", "10-K", "a-20251231.htm", "<html/>") +
			doc("2", "EX-21", "ex21.htm", "<html/>") +
			doc("3", "EX-101.SCH", "a-20251231.xsd", "<schema/>") +
			doc("4", "XML", "a-20251231_htm.xml", xbrlDoc) +
			doc("5", "XML", "FilingSummary.xml", "<FilingSummary/>"), "a-20251231_htm.xml"},
		{"classic EX-101.INS", doc("1", "10-K", "a.htm", "<html/>") +
			doc("2", "EX-101.INS", "a-20121231.xml", `<xbrli:xbrl xmlns:xbrli="x"/>`), "a-20121231.xml"},
		{"xml before any data file is not a data file", doc("1", "10-K", "a.xml", xbrlDoc), ""},
		{"no <xbrl in the head", doc("1", "10-K", "a.htm", "<html/>") +
			doc("2", "XML", "b.xml", "<other/>"), ""},
		{"wrong extension case", doc("1", "10-K", "a.htm", "<html/>") +
			doc("2", "EX-101.INS", "a.Xml", xbrlDoc), ""},
		{"the last candidate wins", doc("1", "10-K", "a.htm", "<html/>") +
			doc("2", "XML", "first.xml", xbrlDoc) + doc("3", "XML", "second.xml", xbrlDoc), "second.xml"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sub, err := ParseSubmission("x", tc.text)
			if err != nil {
				t.Fatal(err)
			}
			d, ok := sub.XBRLInstance()
			if got := d.Filename; got != tc.want || ok != (tc.want != "") {
				t.Errorf("got %q (%v), want %q", got, ok, tc.want)
			}
		})
	}
}

func TestParseInstance(t *testing.T) {
	const doc = `<?xml version="1.0" encoding="utf-8"?>
<xbrl xmlns="http://www.xbrl.org/2003/instance" xmlns:dei="http://xbrl.sec.gov/dei/2024"
  xmlns:us-gaap="http://fasb.org/us-gaap/2024" xmlns:iso4217="http://www.xbrl.org/2003/iso4217"
  xmlns:xbrldi="http://xbrl.org/2006/xbrldi" xmlns:srt="http://fasb.org/srt/2024" xmlns:co="http://co.example/20251031">
  <context id="fy"><entity><identifier scheme="http://www.sec.gov/CIK">1</identifier></entity>
    <period><startDate>2024-11-01</startDate><endDate>2025-10-31</endDate></period></context>
  <context id="q"><entity><identifier scheme="http://www.sec.gov/CIK">1</identifier>
    <segment><xbrldi:explicitMember dimension="srt:StatementBusinessSegmentsAxis">co:ServerMember</xbrldi:explicitMember>
      <xbrldi:typedMember dimension="co:LineAxis"><co:dom>  line-9  </co:dom></xbrldi:typedMember>
      <xbrldi:typedMember dimension="co:EmptyAxis"><co:empty/></xbrldi:typedMember>
      <xbrldi:explicitMember dimension="srt:ConsolidationItemsAxis">us-gaap:OperatingSegmentsMember</xbrldi:explicitMember>
    </segment></entity>
    <period><startDate>2025-05-01</startDate><endDate>2025-08-03</endDate></period></context>
  <context id="i"><entity><identifier scheme="http://www.sec.gov/CIK">1</identifier></entity>
    <period><instant>2025-11-15</instant></period></context>
  <context id="f"><entity><identifier scheme="http://www.sec.gov/CIK">1</identifier></entity>
    <period><forever/></period></context>
  <unit id="usd"><measure>iso4217:USD</measure></unit>
  <unit id="eps"><divide><unitNumerator><measure>iso4217:EUR</measure></unitNumerator>
    <unitDenominator><measure>xbrli:shares</measure></unitDenominator></divide></unit>
  <dei:CurrentFiscalYearEndDate contextRef="fy">--10-31</dei:CurrentFiscalYearEndDate>
  <us-gaap:Revenues contextRef="fy" unitRef="usd" decimals="-6">100</us-gaap:Revenues>
  <us-gaap:Revenues contextRef="q" unitRef="usd" decimals="-6"> 40 </us-gaap:Revenues>
  <us-gaap:EarningsPerShareBasic contextRef="fy" unitRef="eps" decimals="2">1.5</us-gaap:EarningsPerShareBasic>
  <us-gaap:Revenues contextRef="fy" unitRef="usd" decimals="-6">100</us-gaap:Revenues>
  <dei:DocumentType contextRef="i">10-K</dei:DocumentType>
  <dei:Other contextRef="f">x</dei:Other>
</xbrl>`
	inst, err := ParseInstance([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	type view struct {
		Concept, Ctx, Value, Currency, Type, Start, End, Instant, FP string
		Num                                                          *float64
		FY                                                           *int
		Dims                                                         []Dimension
	}
	f := func(v float64) *float64 { return &v }
	i := func(v int) *int { return &v }
	var got []view
	for _, x := range inst.Facts {
		got = append(got, view{x.Concept, x.ContextRef, x.Value, x.Currency, x.PeriodType, x.PeriodStart, x.PeriodEnd,
			x.PeriodInstant, x.FiscalPeriod, x.NumericValue, x.FiscalYear, x.Dimensions})
	}
	want := []view{
		{Concept: "dei:CurrentFiscalYearEndDate", Ctx: "fy", Value: "--10-31", Type: "duration", Start: "2024-11-01", End: "2025-10-31", FP: "FY", FY: i(2025)},
		{Concept: "us-gaap:Revenues", Ctx: "q", Value: "40", Currency: "USD", Type: "duration", Start: "2025-05-01", End: "2025-08-03",
			FP: "Q3", Num: f(40), FY: i(2025), Dims: []Dimension{
				{"srt:StatementBusinessSegmentsAxis", "co:ServerMember"},
				{"srt:ConsolidationItemsAxis", "us-gaap:OperatingSegmentsMember"},
				{"co:LineAxis", "line-9"},
				{"co:EmptyAxis", "{http://co.example/20251031}empty"},
			}},
		{Concept: "us-gaap:EarningsPerShareBasic", Ctx: "fy", Value: "1.5", Currency: "EUR", Type: "duration", Start: "2024-11-01", End: "2025-10-31", FP: "FY", Num: f(1.5), FY: i(2025)},
		// The repeated (concept, context) moves its first occurrence here.
		{Concept: "us-gaap:Revenues", Ctx: "fy", Value: "100", Currency: "USD", Type: "duration", Start: "2024-11-01", End: "2025-10-31", FP: "FY", Num: f(100), FY: i(2025)},
		{Concept: "us-gaap:Revenues", Ctx: "fy", Value: "100", Currency: "USD", Type: "duration", Start: "2024-11-01", End: "2025-10-31", FP: "FY", Num: f(100), FY: i(2025)},
		{Concept: "dei:DocumentType", Ctx: "i", Value: "10-K", Type: "instant", Instant: "2025-11-15", FY: i(2026)},
		{Concept: "dei:Other", Ctx: "f", Value: "x", Type: "forever"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("facts (-want +got):\n%s", diff)
	}
}

func TestFiscalHelpers(t *testing.T) {
	cases := []struct {
		end     string
		fyMonth int
		want    string
	}{
		{"2026-07-26", 1, "Q2"},  // NVIDIA: FY ends January
		{"2026-07-03", 12, "Q2"}, // first week of July belongs to June
		{"2026-01-04", 12, "Q4"},
		{"2025-12-31", 12, "Q4"},
		{"2026-03-31", 10, "Q2"},
	}
	for _, c := range cases {
		end := xbrlDate(t, c.end)
		if got := instQuarterForDate(end, c.fyMonth); got != c.want {
			t.Errorf("quarter(%s, fy %d) = %s, want %s", c.end, c.fyMonth, got, c.want)
		}
	}
	if got := instFiscalYearForDate(xbrlDate(t, "2024-12-15"), 9, 30); got != 2025 {
		t.Errorf("fiscal year = %d, want 2025", got)
	}
	if got := instFiscalYearForDate(xbrlDate(t, "2024-02-29"), 2, 31); got != 2024 {
		t.Errorf("fiscal year (clamped day) = %d, want 2024", got)
	}
}

func xbrlDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
