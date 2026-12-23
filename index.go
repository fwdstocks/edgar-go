package edgar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// IndexEntry is one row of the EDGAR form index.
type IndexEntry struct {
	Form        string
	Company     string
	CIK         int
	FilingDate  time.Time // a date (UTC midnight)
	AccessionNo string
}

// Filings lists the filings of forms (and their "/A" amendments) filed from
// start to end inclusive, like edgar.get_filings(form=forms,
// filing_date="start:end"): the quarterly full-index form.gz of every
// calendar quarter the window touches, filtered, then sorted newest date
// first, then by the edgartools form priority, then by form name (a stable
// sort, so ties keep index order). A form index the SEC has not published
// yet at the start of a quarter (403 in the first business day) reads as
// empty, as in edgartools.
func (c *Client) Filings(ctx context.Context, forms []string, start, end time.Time) ([]IndexEntry, error) {
	if end.Before(start) {
		return nil, fmt.Errorf("edgar: filing window %s:%s is inverted", start.Format(time.DateOnly), end.Format(time.DateOnly))
	}
	wanted := map[string]bool{}
	for _, f := range forms {
		wanted[f] = true
		wanted[f+"/A"] = true
	}
	var all []IndexEntry
	for _, yq := range yearQuarters(start, end) {
		entries, err := c.formIndex(ctx, yq[0], yq[1])
		if err != nil {
			return nil, err
		}
		all = append(all, entries...)
	}
	startDay, endDay := dateOnly(start), dateOnly(end)
	var out []IndexEntry
	for _, e := range all {
		if !wanted[e.Form] || e.FilingDate.Before(startDay) || e.FilingDate.After(endDay) {
			continue
		}
		out = append(out, e)
	}
	sortByPriority(out)
	return out, nil
}

func (c *Client) formIndex(ctx context.Context, year, quarter int) ([]IndexEntry, error) {
	body, err := c.get(ctx, fmt.Sprintf("/Archives/edgar/full-index/%d/QTR%d/form.gz", year, quarter))
	var status *StatusError
	if errors.As(err, &status) && status.Status == 403 && isStartOfQuarter(c.now()) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseFormIndex(body)
}

var fieldDelimiter = regexp.MustCompile(` {2,}`)

// ParseFormIndex reads a form.idx body: rows after the "-----" rule, fields
// split on runs of two or more spaces (edgartools read_index_file).
func ParseFormIndex(body []byte) ([]IndexEntry, error) {
	lines := strings.Split(strings.TrimRight(string(body), "\n"), "\n")
	start := 0
	for i, line := range lines {
		if strings.HasPrefix(line, "-----") {
			start = i + 1
			break
		}
	}
	var out []IndexEntry
	for _, line := range lines[start:] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		row := fieldDelimiter.Split(line, -1)
		if len(row) < 5 {
			return nil, fmt.Errorf("edgar: malformed index row %q", line)
		}
		cik, err := strconv.Atoi(row[len(row)-3])
		if err != nil {
			return nil, fmt.Errorf("edgar: index row %q: cik: %w", line, err)
		}
		date, err := time.Parse(time.DateOnly, row[len(row)-2])
		if err != nil {
			return nil, fmt.Errorf("edgar: index row %q: date: %w", line, err)
		}
		path := row[len(row)-1]
		if len(path) < 24 {
			return nil, fmt.Errorf("edgar: index row %q: short path", line)
		}
		out = append(out, IndexEntry{
			Form:        row[0],
			Company:     strings.Join(row[1:len(row)-3], " "),
			CIK:         cik,
			FilingDate:  date,
			AccessionNo: path[len(path)-24 : len(path)-4],
		})
	}
	return out, nil
}

// formPriority is edgartools' default priority_sorted_forms.
var formPriority = []string{"10-Q", "10-Q/A", "10-K", "10-K/A", "8-K", "8-K/A",
	"6-K", "6-K/A", "13F-HR", "144", "4", "D", "SC 13D", "SC 13G"}

func priority(form string) int {
	if i := slices.Index(formPriority, form); i >= 0 {
		return i
	}
	return len(formPriority)
}

func sortByPriority(entries []IndexEntry) {
	slices.SortStableFunc(entries, func(a, b IndexEntry) int {
		if c := b.FilingDate.Compare(a.FilingDate); c != 0 {
			return c
		}
		if c := priority(a.Form) - priority(b.Form); c != 0 {
			return c
		}
		return strings.Compare(a.Form, b.Form)
	})
}

// yearQuarters is edgartools filing_date_to_year_quarters for a range.
func yearQuarters(start, end time.Time) [][2]int {
	sq, eq := (int(start.Month())-1)/3+1, (int(end.Month())-1)/3+1
	var out [][2]int
	for y := start.Year(); y <= end.Year(); y++ {
		from, to := 1, 4
		if y == start.Year() {
			from = sq
		}
		if y == end.Year() {
			to = eq
		}
		for q := from; q <= to; q++ {
			out = append(out, [2]int{y, q})
		}
	}
	return out
}

// isStartOfQuarter: the first business day after a quarter begins, when the
// SEC may not have published the new quarter's index yet.
func isStartOfQuarter(now time.Time) bool {
	today := dateOnly(now)
	if today.Day() > 5 || (today.Month()-1)%3 != 0 {
		return false
	}
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	next := first.AddDate(0, 0, 1)
	for next.Weekday() == time.Saturday || next.Weekday() == time.Sunday {
		next = next.AddDate(0, 0, 1)
	}
	return !today.After(next)
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func bytesReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }
