# edgar-go

[![Go Reference](https://pkg.go.dev/badge/github.com/fwdstocks/edgar-go.svg)](https://pkg.go.dev/github.com/fwdstocks/edgar-go)
[![CI](https://github.com/fwdstocks/edgar-go/actions/workflows/ci.yml/badge.svg)](https://github.com/fwdstocks/edgar-go/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.22%2B-00ADD8.svg)](https://go.dev/)

A **lightweight, production-tested Go client for SEC EDGAR** — built in production at [**FwdStocks**](https://fwdstocks.com) to power forward-looking US equity research and SEC-grounded management guidance accountability across NYSE & NASDAQ.

`edgar-go` brings the ergonomics and semantics of Python's `edgartools` to Go: document-order XBRL fact preservation, form-priority sorting, inline-XBRL instance selection, and SEC Fair-Access rate limiting out of the box.

## Why `edgar-go`?

- **SEC Fair-Access compliant by default** — process-wide 10 req/s token bucket shared across `www.sec.gov` and `data.sec.gov`, mandatory `User-Agent` identity header, transparent gzip decompression, and exponential backoff honoring `Retry-After` on HTTP `429` / `503`.
- **Minimal dependencies** — pure Go standard library for HTTP, rate limiting, submissions, companyfacts, frames, indexes, and tickers (uses only `github.com/polygon-io/xbrl-parser` for XBRL instance XML parsing).
- **Exact document ordering** — streaming JSON decoders preserve the SEC's exact field and fact order (where Go maps would scramble tie-breaking order in `companyfacts` and market-cap order in `company_tickers.json`).
- **On-demand pagination** — `Company.LatestFilings` reads recent filings first and transparently fetches older SEC submission pages only when needed.

## Install

```bash
go get github.com/fwdstocks/edgar-go
```

## API Overview

| Method / Function | SEC Endpoint | Description |
|---|---|---|
| `edgar.New(identity)` | — | Create a rate-limited client with SEC-required `User-Agent` |
| `c.CompanyTickers(ctx)` | `/files/company_tickers.json` | All ticker ↔ CIK mappings in SEC market-cap order |
| `c.ExchangeListedCIKs(ctx)` | `/files/company_tickers_exchange.json` | CIKs of exchange-listed issuers (NYSE, NASDAQ, etc.) |
| `c.Company(ctx, cik)` | `/submissions/CIK{cik}.json` | Company filing index with lazy `LatestFilings(ctx, form, n)` |
| `c.RecentFilings(ctx, cik)` | `/submissions/CIK{cik}.json` | Recent filings list for a CIK |
| `c.CompanyFacts(ctx, cik)` | `/api/xbrl/companyfacts/CIK{cik}.json` | Flattened US-GAAP / IFRS / DEI XBRL facts in document order |
| `c.Frame(ctx, tax, concept, unit, period)` | `/api/xbrl/frames/...` | Cross-company concept values for a single calendar period |
| `c.Filings(ctx, forms, start, end)` | `/Archives/edgar/full-index/.../form.gz` | Quarterly form index filtered by form & date window |
| `c.Submission(ctx, cik, accessionNo)` | `/Archives/edgar/data/.../{accn}.txt` | Full submission text with `PrimaryXML()`, `Find()`, `XBRLInstance()` |
| `edgar.ParseInstance(content)` | — | Parse an XBRL instance document with dimensions & fiscal periods |

---

## Usage Examples

### 1. Initialize Client & Handle Errors

The SEC requires every automated client to declare a descriptive `User-Agent` with a contact email.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	edgar "github.com/fwdstocks/edgar-go"
)

func main() {
	client := edgar.New("YourAppName contact@yourdomain.com")
	ctx := context.Background()

	facts, err := client.CompanyFacts(ctx, 320193) // Apple Inc.
	if errors.Is(err, edgar.ErrNotFound) {
		fmt.Println("Filer has no XBRL company facts")
		return
	}
	var statusErr *edgar.StatusError
	if errors.As(err, &statusErr) {
		log.Fatalf("SEC returned HTTP %d for %s", statusErr.Status, statusErr.URL)
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Loaded %d facts for %s (CIK %d)\n", len(facts.Facts), facts.EntityName, facts.CIK)
}
```

### 2. Ticker ↔ CIK Lookup

```go
tickers, err := client.CompanyTickers(ctx)
if err != nil {
	log.Fatal(err)
}
for _, t := range tickers[:5] {
	fmt.Printf("%-6s CIK=%010d  %s\n", t.Ticker, t.CIK, t.Title)
}
```

### 3. Latest 10-K / 10-Q Filings for a Company

`LatestFilings` automatically pages through older SEC submission archive files if the newest ~1,000 filings don't contain `n` matches.

```go
co, err := client.Company(ctx, 320193)
if err != nil {
	log.Fatal(err)
}
filings, err := co.LatestFilings(ctx, "10-K", 3)
if err != nil {
	log.Fatal(err)
}
for _, f := range filings {
	fmt.Printf("%s filed %s (accession %s)\n",
		f.Form, f.FilingDate.Format("2006-01-02"), f.AccessionNo)
}
```

### 4. Extract US-GAAP Revenue & Net Income from CompanyFacts

Fact values are preserved as exact `json.Number` strings to avoid floating-point drift.

```go
facts, err := client.CompanyFacts(ctx, 320193)
if err != nil {
	log.Fatal(err)
}
for _, f := range facts.Facts {
	if f.Taxonomy == "us-gaap" && f.Concept == "NetIncomeLoss" && f.Form == "10-K" && f.Unit == "USD" {
		fmt.Printf("FY%d (%s -> %s): $%s (filed %s)\n",
			f.FiscalYear, f.Start.Format("2006-01-02"), f.End.Format("2006-01-02"),
			f.Value, f.Filed.Format("2006-01-02"))
	}
}
```

### 5. Cross-Company XBRL Frames

Fetch one metric across every reporting US issuer in a single request:

```go
period := edgar.InstantFrame(time.Date(2024, 9, 30, 0, 0, 0, 0, time.UTC)) // "CY2024Q3I"
rows, err := client.Frame(ctx, "dei", "EntityCommonStockSharesOutstanding", "shares", period)
if err != nil {
	log.Fatal(err)
}
for _, r := range rows[:5] {
	fmt.Printf("%s (CIK %d): %.0f shares as of %s\n",
		r.Entity, r.CIK, r.Value, r.End.Format("2006-01-02"))
}
```

### 6. Quarterly Form Index, Full Submissions & XBRL / 13F Parsing

```go
start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
end := time.Date(2025, 1, 15, 0, 0, 0, 0, time.UTC)

entries, err := client.Filings(ctx, []string{"10-K", "13F-HR"}, start, end)
if err != nil {
	log.Fatal(err)
}

// Download a full submission and extract its XBRL instance (or 13F primary XML)
sub, err := client.Submission(ctx, entries[0].CIK, entries[0].AccessionNo)
if err != nil {
	log.Fatal(err)
}

if doc, ok := sub.XBRLInstance(); ok {
	inst, err := edgar.ParseInstance([]byte(doc.Content))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Parsed %d XBRL facts from %s\n", len(inst.Facts), doc.Filename)
}

// For Form 4 / 13F XML filings:
primaryXML := sub.PrimaryXML()
_ = primaryXML
```

---

## Repository Structure

```text
edgar-go/
├── .github/workflows/ci.yml   # GitHub Actions CI (go vet + race-checked tests)
├── docs/API.md                # Exact SEC HTTP Request & Go Response format reference
├── examples/basic/main.go     # Runnable end-to-end example
├── client.go                  # Rate-limited HTTP client & error types
├── companyfacts.go            # XBRL CompanyFacts parser & client method
├── frames.go                  # Cross-company XBRL Frames parser & client method
├── index.go                   # Quarterly SEC form index parser
├── recent.go                  # Recent submissions parser
├── submission.go              # Full submission & PrimaryXML / XBRLInstance helpers
├── submissions.go             # Company filings & lazy pagination
├── tickers.go                 # Ticker ↔ CIK & exchange-listed directory
├── xbrl.go                    # XBRL instance parser wrapper
├── CONTRIBUTING.md            # Contribution guidelines
└── SECURITY.md                # Vulnerability reporting & SEC identity privacy
```

## Request & Response Format

See **[docs/API.md](docs/API.md)** for the full HTTP Request URLs, required headers (`User-Agent`, `Accept-Encoding: gzip`), and Go Response struct definitions across all 6 endpoints (`Company`, `CompanyFacts`, `Frame`, `CompanyTickers`, `Filings`, and `Submission`), and **[examples/basic/main.go](examples/basic/main.go)** for a runnable program.

Also see [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## SEC Rate Limiting & Fair Access

Every `edgar.Client` shares a single process-wide token bucket capped at **10 requests/second** across both `www.sec.gov` and `data.sec.gov`. If the SEC responds with `429 Too Many Requests` or `503 Service Unavailable`, `edgar-go` automatically retries up to 5 times with exponential backoff (respecting `Retry-After` headers when present) while honoring `context.Context` cancellation.

## Running Tests

```bash
go test -v ./...
```

Offline parsers (`ParseCompanyFacts`, `ParseFrame`, `ParseFormIndex`, `ParseRecentFilings`, `ParseSubmission`, `ParseInstance`) are also exported so you can unit-test your own ingestion logic against saved fixtures with zero network calls.

## Built by FwdStocks

`edgar-go` is extracted directly from the production SEC ingestion pipeline powering [**FwdStocks**](https://fwdstocks.com) — a forward-looking US equity research and management guidance accountability platform built for active stock pickers, buy-side analysts, and family offices.

Want pre-verified SEC 10-K/10-Q management guidance track records inside Claude or ChatGPT without building your own ingestion pipeline? Connect directly to the [**FwdStocks MCP Server**](https://fwdstocks.com/mcp).

## License

[MIT](LICENSE)
