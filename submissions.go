package edgar

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// Company filing history from data.sec.gov/submissions — edgartools'
// Company(cik) and Company.get_filings(form=..., amendments=False).latest(n).

// Filing is one row of a company's filing history.
type Filing struct {
	AccessionNo string
	Form        string
	FilingDate  time.Time // a date (UTC midnight)
}

// Company is a filer's submissions index: the recent filings (the SEC's
// newest ~1,000) plus the names of the older pages, fetched on demand.
type Company struct {
	CIK       int
	client    *Client
	filings   []Filing
	older     []string
	loadedAll bool
}

// submissionColumns is the column layout shared by filings.recent and the
// older pages.
type submissionColumns struct {
	AccessionNumber []string `json:"accessionNumber"`
	FilingDate      []string `json:"filingDate"`
	Form            []string `json:"form"`
}

func (s submissionColumns) rows() ([]Filing, error) {
	n := len(s.AccessionNumber)
	if len(s.FilingDate) != n || len(s.Form) != n {
		return nil, fmt.Errorf("edgar: submissions columns have different lengths (%d/%d/%d)", n, len(s.FilingDate), len(s.Form))
	}
	out := make([]Filing, 0, n)
	for i := range n {
		d, err := time.Parse(time.DateOnly, s.FilingDate[i])
		if err != nil {
			return nil, fmt.Errorf("edgar: filing %s: date %q: %w", s.AccessionNumber[i], s.FilingDate[i], err)
		}
		out = append(out, Filing{AccessionNo: s.AccessionNumber[i], Form: s.Form[i], FilingDate: d})
	}
	return out, nil
}

// Company fetches cik's submissions index (one request; older pages load
// only when LatestFilings needs them).
func (c *Client) Company(ctx context.Context, cik int) (*Company, error) {
	body, err := c.getData(ctx, fmt.Sprintf("/submissions/CIK%010d.json", cik))
	if err != nil {
		return nil, err
	}
	return parseCompany(c, cik, body)
}

func parseCompany(c *Client, cik int, body []byte) (*Company, error) {
	var doc struct {
		Filings struct {
			Recent submissionColumns `json:"recent"`
			Files  []struct {
				Name string `json:"name"`
			} `json:"files"`
		} `json:"filings"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("edgar: submissions for CIK %d: %w", cik, err)
	}
	filings, err := doc.Filings.Recent.rows()
	if err != nil {
		return nil, err
	}
	co := &Company{CIK: cik, client: c, filings: filings}
	for _, f := range doc.Filings.Files {
		co.older = append(co.older, f.Name)
	}
	return co, nil
}

// LatestFilings is get_filings(form=form, amendments=False).latest(n): the
// n most recently filed filings of exactly that form, newest first (ties in
// index order). The older pages are fetched only when the recent index has
// fewer than n — every older filing predates every recent one, so the
// result is the same as reading the whole history.
func (co *Company) LatestFilings(ctx context.Context, form string, n int) ([]Filing, error) {
	matches := matchingForm(co.filings, form)
	if len(matches) < n && !co.loadedAll {
		for _, name := range co.older {
			body, err := co.client.getData(ctx, "/submissions/"+name)
			if err != nil {
				return nil, err
			}
			var page submissionColumns
			if err := json.Unmarshal(body, &page); err != nil {
				return nil, fmt.Errorf("edgar: submissions page %s: %w", name, err)
			}
			rows, err := page.rows()
			if err != nil {
				return nil, err
			}
			co.filings = append(co.filings, rows...)
		}
		co.loadedAll = true
		matches = matchingForm(co.filings, form)
	}
	slices.SortStableFunc(matches, func(a, b Filing) int { return b.FilingDate.Compare(a.FilingDate) })
	if len(matches) > n {
		matches = matches[:n]
	}
	return matches, nil
}

func matchingForm(filings []Filing, form string) []Filing {
	var out []Filing
	for _, f := range filings {
		if f.Form == form {
			out = append(out, f)
		}
	}
	return out
}

// ExchangeListedCIKs returns the CIKs of SEC's company_tickers_exchange.json
// in feed order (roughly market cap, largest first), first occurrence only.
func (c *Client) ExchangeListedCIKs(ctx context.Context) ([]int, error) {
	body, err := c.get(ctx, "/files/company_tickers_exchange.json")
	if err != nil {
		return nil, err
	}
	return parseExchangeListedCIKs(body)
}

func parseExchangeListedCIKs(body []byte) ([]int, error) {
	var doc struct {
		Fields []string            `json:"fields"`
		Data   [][]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("edgar: company_tickers_exchange.json: %w", err)
	}
	col := slices.Index(doc.Fields, "cik")
	if col < 0 {
		return nil, fmt.Errorf("edgar: company_tickers_exchange.json has no cik field (fields %v)", doc.Fields)
	}
	seen := map[int]bool{}
	var out []int
	for _, row := range doc.Data {
		if col >= len(row) {
			continue
		}
		cik, err := strconv.Atoi(string(row[col]))
		if err != nil {
			var s string
			if json.Unmarshal(row[col], &s) != nil {
				continue
			}
			if cik, err = strconv.Atoi(s); err != nil {
				continue
			}
		}
		if seen[cik] {
			continue
		}
		seen[cik] = true
		out = append(out, cik)
	}
	return out, nil
}
