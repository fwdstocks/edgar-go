package edgar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// CompanyTicker is one entry of the SEC's company_tickers.json.
type CompanyTicker struct {
	CIK    int64  `json:"cik_str"`
	Ticker string `json:"ticker"`
	Title  string `json:"title"`
}

// companyTickersPath is the SEC's official ticker ↔ CIK file.
const companyTickersPath = "/files/company_tickers.json"

// CompanyTickers fetches the SEC's company_tickers.json and returns its
// entries in file order ("0", "1", ...), which the SEC publishes roughly by
// market capitalisation, largest first. Duplicate tickers (share classes of
// one issuer) are kept as listed.
func (c *Client) CompanyTickers(ctx context.Context) ([]CompanyTicker, error) {
	body, err := c.get(ctx, companyTickersPath)
	if err != nil {
		return nil, err
	}
	return parseCompanyTickers(body)
}

// parseCompanyTickers decodes the object's members in document order (a Go
// map would lose it).
func parseCompanyTickers(body []byte) ([]CompanyTicker, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("edgar: company_tickers.json: expected an object")
	}
	var out []CompanyTicker
	for dec.More() {
		if _, err := dec.Token(); err != nil { // the member key ("0", "1", ...)
			return nil, fmt.Errorf("edgar: company_tickers.json: %w", err)
		}
		var t CompanyTicker
		if err := dec.Decode(&t); err != nil {
			return nil, fmt.Errorf("edgar: company_tickers.json: %w", err)
		}
		out = append(out, t)
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("edgar: company_tickers.json: %w", err)
	}
	return out, nil
}
