package edgar

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// RecentFiling is one row of a company's recent-filings list
// (data.sec.gov/submissions), newest first.
type RecentFiling struct {
	AccessionNo string
	Form        string
	FiledOn     time.Time
	// Items are an 8-K's item numbers, e.g. "2.02,9.01" (2.02 = results of
	// operations).
	Items string
}

// RecentFilings lists cik's recent filings from its submissions feed.
func (c *Client) RecentFilings(ctx context.Context, cik int) ([]RecentFiling, error) {
	body, err := c.getData(ctx, fmt.Sprintf("/submissions/CIK%010d.json", cik))
	if err != nil {
		return nil, err
	}
	return ParseRecentFilings(body)
}

// ParseRecentFilings reads the submissions feed's filings.recent columns.
func ParseRecentFilings(body []byte) ([]RecentFiling, error) {
	var feed struct {
		Filings struct {
			Recent struct {
				AccessionNumber []string `json:"accessionNumber"`
				Form            []string `json:"form"`
				FilingDate      []string `json:"filingDate"`
				Items           []string `json:"items"`
			} `json:"recent"`
		} `json:"filings"`
	}
	if err := json.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("edgar: submissions feed: %w", err)
	}
	r := feed.Filings.Recent
	if len(r.Form) != len(r.AccessionNumber) || len(r.FilingDate) != len(r.AccessionNumber) || len(r.Items) != len(r.AccessionNumber) {
		return nil, fmt.Errorf("edgar: submissions feed: column lengths differ")
	}
	out := make([]RecentFiling, 0, len(r.AccessionNumber))
	for i := range r.AccessionNumber {
		filed, err := time.Parse(time.DateOnly, r.FilingDate[i])
		if err != nil {
			return nil, fmt.Errorf("edgar: submissions feed: filing date %q: %w", r.FilingDate[i], err)
		}
		out = append(out, RecentFiling{AccessionNo: r.AccessionNumber[i], Form: r.Form[i], FiledOn: filed, Items: r.Items[i]})
	}
	return out, nil
}
