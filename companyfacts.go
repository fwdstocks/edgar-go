package edgar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// CompanyFacts is a filer's XBRL company facts (data.sec.gov
// /api/xbrl/companyfacts/CIK##########.json): every non-dimensioned fact the
// filer has ever tagged, flattened in the document's order — taxonomy, then
// concept, then unit, then the unit's facts. The order is kept because
// consumers that break ties by position ("the later-listed fact wins") must
// see the facts exactly as the SEC lists them.
type CompanyFacts struct {
	CIK        int
	EntityName string
	Facts      []Fact
}

// Fact is one reported value of a concept.
type Fact struct {
	Taxonomy    string // e.g. "us-gaap", "ifrs-full", "dei"
	Concept     string // local name, e.g. "NetIncomeLoss"
	Label       string // the concept's label ("" when the SEC gives none)
	Description string
	Unit        string // the SEC unit key, e.g. "USD", "USD/shares", "shares", "BRL"

	// Value is the reported number exactly as the JSON spells it.
	Value json.Number
	// Start is the zero time for an instant fact (no "start").
	Start time.Time
	End   time.Time
	// Filed is the filing date of the report the value was taken from.
	Filed time.Time

	Accession     string // "accn"
	FiscalYear    int    // "fy" (0 when absent or null)
	FiscalPeriod  string // "fp": FY, Q1..Q4
	Form          string // "form": 10-K, 10-Q, 20-F, DEF 14A, ...
	Frame         string // "frame", e.g. CY2023Q4I ("" when absent)
	HasFiscalYear bool
}

// CompanyFacts fetches the company facts of cik. A filer with no XBRL facts
// answers 404, returned as ErrNotFound.
func (c *Client) CompanyFacts(ctx context.Context, cik int) (*CompanyFacts, error) {
	body, err := c.getData(ctx, fmt.Sprintf("/api/xbrl/companyfacts/CIK%010d.json", cik))
	if err != nil {
		return nil, err
	}
	return ParseCompanyFacts(body)
}

type rawFact struct {
	Start string       `json:"start"`
	End   string       `json:"end"`
	Val   *json.Number `json:"val"`
	Accn  string       `json:"accn"`
	FY    *int         `json:"fy"`
	FP    *string      `json:"fp"`
	Form  string       `json:"form"`
	Filed string       `json:"filed"`
	Frame string       `json:"frame"`
}

// ParseCompanyFacts decodes a companyfacts document, keeping document order.
// Facts without a value ("val" missing or null) are dropped; dates that are
// not YYYY-MM-DD read as the zero time.
func ParseCompanyFacts(body []byte) (*CompanyFacts, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	out := &CompanyFacts{}
	err := objectEach(dec, func(key string) error {
		switch key {
		case "cik":
			// Usually a number (320193), but newer filers' feeds carry it as a
			// zero-padded string ("0001991792").
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return err
			}
			n, err := strconv.Atoi(strings.Trim(string(raw), `"`))
			if err != nil {
				return fmt.Errorf("cik %s: %w", raw, err)
			}
			out.CIK = n
		case "entityName":
			var v *string
			if err := dec.Decode(&v); err != nil {
				return err
			}
			if v != nil {
				out.EntityName = *v
			}
		case "facts":
			return objectEach(dec, func(taxonomy string) error {
				return objectEach(dec, func(concept string) error {
					return parseConcept(dec, taxonomy, concept, out)
				})
			})
		default:
			return skipValue(dec)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("edgar: companyfacts: %w", err)
	}
	return out, nil
}

func parseConcept(dec *json.Decoder, taxonomy, concept string, out *CompanyFacts) error {
	label, description := "", ""
	var units []struct {
		name  string
		facts []rawFact
	}
	err := objectEach(dec, func(key string) error {
		switch key {
		case "label", "description":
			var v *string
			if err := dec.Decode(&v); err != nil {
				return err
			}
			if v != nil && key == "label" {
				label = *v
			} else if v != nil {
				description = *v
			}
			return nil
		case "units":
			return objectEach(dec, func(unit string) error {
				var facts []rawFact
				if err := dec.Decode(&facts); err != nil {
					return fmt.Errorf("%s:%s %s: %w", taxonomy, concept, unit, err)
				}
				units = append(units, struct {
					name  string
					facts []rawFact
				}{unit, facts})
				return nil
			})
		default:
			return skipValue(dec)
		}
	})
	if err != nil {
		return err
	}
	for _, u := range units {
		for _, f := range u.facts {
			if f.Val == nil {
				continue
			}
			fact := Fact{
				Taxonomy: taxonomy, Concept: concept, Label: label, Description: description, Unit: u.name,
				Value: *f.Val, Start: parseDay(f.Start), End: parseDay(f.End), Filed: parseDay(f.Filed),
				Accession: f.Accn, Form: f.Form, Frame: f.Frame,
			}
			if f.FY != nil {
				fact.FiscalYear, fact.HasFiscalYear = *f.FY, true
			}
			if f.FP != nil {
				fact.FiscalPeriod = *f.FP
			}
			out.Facts = append(out.Facts, fact)
		}
	}
	return nil
}

func parseDay(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// objectEach reads a JSON object from dec and calls fn for every key, in
// document order; fn must consume the key's value. A null object is empty.
func objectEach(dec *json.Decoder, fn func(key string) error) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return fmt.Errorf("expected an object, got %v", tok)
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := tok.(string)
		if !ok {
			return fmt.Errorf("expected an object key, got %v", tok)
		}
		if err := fn(key); err != nil {
			return err
		}
	}
	_, err = dec.Token() // '}'
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

func skipValue(dec *json.Decoder) error {
	var v json.RawMessage
	return dec.Decode(&v)
}
