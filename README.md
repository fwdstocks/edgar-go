# edgar-go

[![Go Reference](https://pkg.go.dev/badge/github.com/fwdstocks/edgar-go.svg)](https://pkg.go.dev/github.com/fwdstocks/edgar-go)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

A **lightweight, production-tested Go client for SEC EDGAR** — built and battle-tested in production at [**FwdStocks**](https://fwdstocks.com) to power forward-looking US equity research and SEC-grounded management guidance accountability.

## Features

- **Minimal dependencies** — pure Go standard library for HTTP, rate limiting, submissions, companyfacts, frames, and tickers (uses only `polygon-io/xbrl-parser` for XBRL instance parsing).
- **SEC Fair-Access compliant** — process-wide 10 req/s token bucket shared across `www.sec.gov` and `data.sec.gov`, required `User-Agent` identity header, and exponential backoff with `Retry-After` on HTTP `429` / `503`.
- **Company Facts (`data.sec.gov/api/xbrl/companyfacts`)** — streaming JSON parser for US-GAAP and IFRS facts across 10-K/10-Q filings.
- **Company Submissions & Latest Filings** — fetch company metadata, paginated filing history, and exchange-listed CIKs.
- **Quarterly Form Indexes & Full Submissions** — query filings by form type and date window (`10-K`, `10-Q`, `8-K`, `4`, `13F-HR`, etc.) and extract primary XML / attachments.
- **XBRL Frames & Instance Parsing** — cross-company period frames (`frames.go`) and XBRL fact extraction (`xbrl.go`).
- **Ticker ↔ CIK Lookup** — `CompanyTickers` helper for `company_tickers.json`.

## Install

```bash
go get github.com/fwdstocks/edgar-go
```

## Quick Start

```go
package main

import (
	"context"
	"fmt"
	"log"

	edgar "github.com/fwdstocks/edgar-go"
)

func main() {
	// SEC requires a descriptive User-Agent with contact email.
	client := edgar.New("YourAppName contact@yourdomain.com")
	ctx := context.Background()

	// 1. Fetch company submissions & latest 10-K filings (Apple CIK: 320193)
	co, err := client.Company(ctx, 320193)
	if err != nil {
		log.Fatal(err)
	}
	filings, err := co.LatestFilings(ctx, "10-K", 3)
	if err != nil {
		log.Fatal(err)
	}
	for _, f := range filings {
		fmt.Printf("%s filed %s (accession %s)\n", f.Form, f.FilingDate.Format("2006-01-02"), f.AccessionNumber)
	}

	// 2. Fetch SEC XBRL CompanyFacts
	facts, err := client.CompanyFacts(ctx, 320193)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Loaded %s facts for %s\n", facts.EntityName, facts.CIK)
}
```

## Built by FwdStocks

`edgar-go` is extracted directly from the production ingestion pipeline behind [**FwdStocks**](https://fwdstocks.com) — a forward-looking US equity research and management guidance accountability platform covering NYSE & NASDAQ equities.

If you are building AI investing workflows in Claude or ChatGPT and want pre-verified SEC 10-K/10-Q guidance track records out of the box, check out the [**FwdStocks MCP Server**](https://fwdstocks.com/mcp).

## Running Tests

```bash
go test -v ./...
```

## License

[MIT](LICENSE)
