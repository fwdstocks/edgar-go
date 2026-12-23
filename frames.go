package edgar

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// FrameFact is one company's value in a frame: the latest value it reported
// for the concept within the frame's calendar period.
type FrameFact struct {
	CIK       int
	Entity    string
	End       time.Time // the date the value is as of
	Value     float64
	Accession string
}

// Frame fetches one concept for every filer in one calendar period, e.g.
// dei/EntityCommonStockSharesOutstanding/shares/CY2024Q3I (an instant during
// Jul-Sep 2024). A company that reports the concept only by class (Alphabet's
// share classes) is not in the frame: the SEC keeps undimensioned values only.
func (c *Client) Frame(ctx context.Context, taxonomy, concept, unit, period string) ([]FrameFact, error) {
	body, err := c.getData(ctx, fmt.Sprintf("/api/xbrl/frames/%s/%s/%s/%s.json", taxonomy, concept, unit, period))
	if err != nil {
		return nil, err
	}
	return ParseFrame(body)
}

// ParseFrame parses a frames API response.
func ParseFrame(body []byte) ([]FrameFact, error) {
	var raw struct {
		Data []struct {
			Accn       string  `json:"accn"`
			CIK        int     `json:"cik"`
			EntityName string  `json:"entityName"`
			End        string  `json:"end"`
			Val        float64 `json:"val"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("edgar frame: %w", err)
	}
	out := make([]FrameFact, 0, len(raw.Data))
	for _, d := range raw.Data {
		out = append(out, FrameFact{CIK: d.CIK, Entity: d.EntityName, End: parseDay(d.End), Value: d.Val, Accession: d.Accn})
	}
	return out, nil
}

// InstantFrame names the calendar quarter holding day as an instant frame:
// 30-Sep-2024 is CY2024Q3I.
func InstantFrame(day time.Time) string {
	return fmt.Sprintf("CY%dQ%dI", day.Year(), (int(day.Month())-1)/3+1)
}
