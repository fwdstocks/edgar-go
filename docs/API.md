# Request & Response Format Reference

Every request sent by `edgar-go` includes:

```http
User-Agent: <identity passed to edgar.New>
Accept-Encoding: gzip
```

Rate-limited globally to **10 requests/second** across `www.sec.gov` and `data.sec.gov`, with up to 5 retries on HTTP `429` / `503`.

---

## 1. Company Submissions (`Company` / `LatestFilings`)

- **HTTP Request:** `GET https://data.sec.gov/submissions/CIK{10-digit-cik}.json`
- **Go Call:** `co, err := client.Company(ctx, 320193)` → `filings, err := co.LatestFilings(ctx, "10-K", 3)`
- **Go Response (`[]Filing`):**
```go
type Filing struct {
    AccessionNo string    // e.g. "0000320193-24-000123"
    Form        string    // e.g. "10-K"
    FilingDate  time.Time // UTC midnight, e.g. 2024-11-01
}
```

## 2. XBRL CompanyFacts (`CompanyFacts`)

- **HTTP Request:** `GET https://data.sec.gov/api/xbrl/companyfacts/CIK{10-digit-cik}.json`
- **Go Call:** `facts, err := client.CompanyFacts(ctx, 320193)`
- **Go Response (`*CompanyFacts`):**
```go
type CompanyFacts struct {
    CIK        int
    EntityName string // e.g. "Apple Inc."
    Facts      []Fact // preserved in exact SEC document order
}

type Fact struct {
    Taxonomy      string      // "us-gaap", "ifrs-full", "dei"
    Concept       string      // e.g. "NetIncomeLoss"
    Label         string
    Description   string
    Unit          string      // "USD", "USD/shares", "shares"
    Value         json.Number // exact JSON number string
    Start         time.Time   // zero for instant facts
    End           time.Time
    Filed         time.Time
    Accession     string
    FiscalYear    int
    FiscalPeriod  string      // "FY", "Q1".."Q4"
    Form          string      // "10-K", "10-Q", "20-F"
    Frame         string      // e.g. "CY2024Q3I"
    HasFiscalYear bool
}
```

## 3. Cross-Company XBRL Frames (`Frame`)

- **HTTP Request:** `GET https://data.sec.gov/api/xbrl/frames/{taxonomy}/{concept}/{unit}/{period}.json`
- **Go Call:** `rows, err := client.Frame(ctx, "dei", "EntityCommonStockSharesOutstanding", "shares", "CY2024Q3I")`
- **Go Response (`[]FrameFact`):**
```go
type FrameFact struct {
    CIK       int
    Entity    string
    End       time.Time
    Value     float64
    Accession string
}
```

## 4. Ticker ↔ CIK Directory (`CompanyTickers`)

- **HTTP Request:** `GET https://www.sec.gov/files/company_tickers.json`
- **Go Call:** `tickers, err := client.CompanyTickers(ctx)`
- **Go Response (`[]CompanyTicker`):**
```go
type CompanyTicker struct {
    CIK    int64  `json:"cik_str"`
    Ticker string `json:"ticker"` // e.g. "AAPL"
    Title  string `json:"title"`  // e.g. "Apple Inc."
}
```

## 5. Quarterly Form Index (`Filings`)

- **HTTP Request:** `GET https://www.sec.gov/Archives/edgar/full-index/{year}/QTR{1..4}/form.gz`
- **Go Call:** `entries, err := client.Filings(ctx, []string{"10-K", "13F-HR"}, start, end)`
- **Go Response (`[]IndexEntry`):**
```go
type IndexEntry struct {
    Form        string
    Company     string
    CIK         int
    FilingDate  time.Time
    AccessionNo string
}
```

## 6. Full Submission & XBRL Instance (`Submission`)

- **HTTP Request:** `GET https://www.sec.gov/Archives/edgar/data/{cik}/{accn-no-dashes}/{accn}.txt`
- **Go Call:** `sub, err := client.Submission(ctx, cik, accessionNo)`
- **Helpers:**
  - `sub.PrimaryXML() string` — primary XML payload (Form 4 / 13F)
  - `sub.Find(docType, ext string) (Document, bool)` — locate specific attachment
  - `sub.XBRLInstance() (Document, bool)` → `edgar.ParseInstance([]byte(doc.Content))`
