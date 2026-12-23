package edgar

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	xbrl "github.com/polygon-io/xbrl-parser"
)

// XBRL instance documents, read the way edgartools' XBRL.from_filing +
// FactsView.get_facts read them, so a Go port of code written against
// edgartools' facts sees the same rows: every fact of the instance with its
// context's period and explicit/typed dimensions (segment only — like
// edgartools, <scenario> is ignored), its unit's ISO 4217 currency, and the
// fiscal year / fiscal period edgartools derives from the period and the
// dei:CurrentFiscalYearEndDate. Parsing rides on xbrl-parser; the edgartools
// semantics (fact order, typed members, fiscal periods) are layered on top.

// XBRLInstance returns the filing's XBRL instance document, chosen as
// edgartools' XBRLAttachments does: among the data files (every document
// after the first .xsd/.xml/.xbrl one, excluding sequence 1), the last one
// typed XML or EX-101.INS, named *.xml or *.XML, whose first 2,000 bytes
// contain "<xbrl". For an inline-XBRL filing that is the extracted
// *_htm.xml; ok is false for a filing without XBRL.
func (s *Submission) XBRLInstance() (doc Document, ok bool) {
	dataFile := false
	for _, d := range s.Documents {
		if d.Sequence == "1" {
			continue
		}
		if !dataFile {
			switch strings.ToLower(path.Ext(d.Filename)) {
			case ".xsd", ".xml", ".xbrl":
				dataFile = true
			}
		}
		if !dataFile || (d.Type != "XML" && d.Type != "EX-101.INS") {
			continue
		}
		if !strings.HasSuffix(d.Filename, ".xml") && !strings.HasSuffix(d.Filename, ".XML") {
			continue
		}
		head := d.Content
		if len(head) > 2000 {
			head = head[:2000]
		}
		if strings.Contains(head, "<xbrl") {
			doc, ok = d, true
		}
	}
	return doc, ok
}

// Dimension is one axis=member pair of a fact's context.
type Dimension struct {
	Axis   string // e.g. "srt:StatementBusinessSegmentsAxis"
	Member string // e.g. "hpe:ServerMember"; a typed member's value
}

// XBRLFact is one fact of an instance document.
type XBRLFact struct {
	Concept      string // "prefix:LocalName", the prefix as declared on the root element
	ContextRef   string
	Value        string // trimmed text
	Decimals     *string
	NumericValue *float64 // float(value), nil when not a number
	Currency     string   // ISO 4217 code of the unit (a ratio unit's numerator), "" for none

	// PeriodType is "instant", "duration" or "forever"; "" when the context
	// is unknown or has no period.
	PeriodType    string
	PeriodStart   string // YYYY-MM-DD as filed, duration only
	PeriodEnd     string
	PeriodInstant string

	// Dimensions: explicit members in document order, then typed members.
	Dimensions []Dimension

	// FiscalYear and FiscalPeriod ("FY", "Q1".."Q4", "YTD6", "YTD9") as
	// edgartools derives them; nil / "" when not derived.
	FiscalYear   *int
	FiscalPeriod string
}

// IsDimensioned reports whether the fact's context carries any dimension.
func (f XBRLFact) IsDimensioned() bool { return len(f.Dimensions) > 0 }

// Instance is a parsed XBRL instance document.
type Instance struct {
	// Facts in edgartools' fact order: document order, except that when a
	// (concept, context) pair repeats, its first occurrence moves to where
	// the second one is (edgartools re-keys it).
	Facts []XBRLFact
}

type instanceContext struct {
	periodType, start, end, instant string
	dims                            []Dimension
}

// ParseInstance parses an XBRL instance document.
func ParseInstance(content []byte) (*Instance, error) {
	prefixes, err := instRootPrefixes(content)
	if err != nil {
		return nil, err
	}
	var raw xbrl.RawXBRL
	if err := xml.Unmarshal(content, &raw); err != nil {
		return nil, fmt.Errorf("edgar: xbrl instance: %w", err)
	}
	var typed map[string][]Dimension
	for _, c := range raw.Contexts {
		for _, s := range c.Entity.Segments {
			if s.XMLName.Local == "typedMember" {
				if typed, err = instTypedMembers(content); err != nil {
					return nil, err
				}
				break
			}
		}
		if typed != nil {
			break
		}
	}

	contexts := map[string]*instanceContext{}
	for _, c := range raw.Contexts {
		if c.ID == "" {
			continue
		}
		ctx := &instanceContext{}
		for _, s := range c.Entity.Segments {
			if s.XMLName.Local != "explicitMember" {
				continue
			}
			dim := instAttr(s.Attributes, "dimension")
			if dim != "" && s.Value != "" {
				ctx.dims = instSetDimension(ctx.dims, dim, s.Value)
			}
		}
		for _, d := range typed[c.ID] {
			ctx.dims = instSetDimension(ctx.dims, d.Axis, d.Member)
		}
		p := c.Period
		if p.Instant != nil && *p.Instant != "" {
			ctx.periodType, ctx.instant = "instant", *p.Instant
		}
		if p.StartDate != nil && p.EndDate != nil && *p.StartDate != "" && *p.EndDate != "" {
			ctx.periodType, ctx.instant, ctx.start, ctx.end = "duration", "", *p.StartDate, *p.EndDate
		}
		if p.Forever != nil {
			ctx.periodType, ctx.instant, ctx.start, ctx.end = "forever", "", "", ""
		}
		contexts[c.ID] = ctx
	}

	currencies := map[string]string{}
	for _, u := range raw.Units {
		if u.ID != "" {
			currencies[u.ID] = instUnitCurrency(u)
		}
	}

	facts := instOrderedFacts(raw.Facts, prefixes)
	fyMonth, fyDay, fiscalOK := instFiscalYearEnd(facts)

	out := make([]XBRLFact, 0, len(facts))
	for _, f := range facts {
		if f.UnitRef != "" {
			f.Currency = currencies[f.UnitRef]
		}
		ctx, ok := contexts[f.ContextRef]
		if ok {
			f.PeriodType = ctx.periodType
			f.PeriodStart, f.PeriodEnd, f.PeriodInstant = ctx.start, ctx.end, ctx.instant
			f.Dimensions = ctx.dims
			if fiscalOK {
				f.FiscalYear, f.FiscalPeriod = instFiscalInfo(ctx, fyMonth, fyDay)
			}
		}
		out = append(out, f.XBRLFact)
	}
	return &Instance{Facts: out}, nil
}

func instAttr(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local && a.Name.Space == "" {
			return a.Value
		}
	}
	return ""
}

// instSetDimension is a dict assignment: a repeated axis keeps its position and
// takes the later member.
func instSetDimension(dims []Dimension, axis, member string) []Dimension {
	for i := range dims {
		if dims[i].Axis == axis {
			dims[i].Member = member
			return dims
		}
	}
	return append(dims, Dimension{Axis: axis, Member: member})
}

// instRootPrefixes maps namespace URI -> prefix from the root element's
// declarations (lxml's root.nsmap without the default namespace).
func instRootPrefixes(content []byte) (map[string]string, error) {
	d := xml.NewDecoder(bytes.NewReader(content))
	for {
		tok, err := d.RawToken()
		if err != nil {
			return nil, fmt.Errorf("edgar: xbrl instance has no root element: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			out := map[string]string{}
			for _, a := range se.Attr {
				if a.Name.Space == "xmlns" && a.Name.Local != "" {
					out[a.Value] = a.Name.Local
				}
			}
			return out, nil
		}
	}
}

// instTypedMembers reads each context's typed dimensions: the first child's
// trimmed text, or its {namespace}local tag when it has none (edgartools).
func instTypedMembers(content []byte) (map[string][]Dimension, error) {
	type child struct {
		XMLName xml.Name
		Text    string `xml:",chardata"`
	}
	type typedMember struct {
		Dimension string  `xml:"dimension,attr"`
		Children  []child `xml:",any"`
	}
	var doc struct {
		Contexts []struct {
			ID    string        `xml:"id,attr"`
			Typed []typedMember `xml:"entity>segment>typedMember"`
		} `xml:"context"`
	}
	if err := xml.Unmarshal(content, &doc); err != nil {
		return nil, fmt.Errorf("edgar: xbrl instance typed members: %w", err)
	}
	out := map[string][]Dimension{}
	for _, c := range doc.Contexts {
		var dims []Dimension
		for _, t := range c.Typed {
			if t.Dimension == "" || len(t.Children) == 0 {
				continue
			}
			first := t.Children[0]
			value := strings.TrimSpace(first.Text)
			if value == "" {
				value = "{" + first.XMLName.Space + "}" + first.XMLName.Local
			}
			dims = instSetDimension(dims, t.Dimension, value)
		}
		out[c.ID] = dims
	}
	return out, nil
}

// instUnitCurrency is edgartools' _unit_currency over its unit parse: the first
// measure anywhere in the unit (a divide's numerator measure included) makes
// it a simple unit; otherwise a divide's first ISO 4217 numerator.
func instUnitCurrency(u xbrl.Unit) string {
	first := ""
	if len(u.Measures) > 0 {
		first = u.Measures[0].Value
	} else if u.Divide != nil && len(u.Divide.Numerator) > 0 {
		first = u.Divide.Numerator[0].Value
	}
	if first != "" {
		return instISO4217(first)
	}
	if u.Divide != nil {
		for _, m := range u.Divide.Numerator {
			if c := instISO4217(m.Value); c != "" {
				return c
			}
		}
	}
	return ""
}

func instISO4217(measure string) string {
	if rest, ok := strings.CutPrefix(measure, "iso4217:"); ok {
		return rest
	}
	return ""
}

type instFact struct {
	XBRLFact
	UnitRef string
	seq     int
}

// instOrderedFacts turns the instance's top-level facts into edgartools' fact
// order and concept names.
func instOrderedFacts(facts []xbrl.Fact, prefixes map[string]string) []instFact {
	type slot struct{ index, count int }
	var out []instFact
	seen := map[string]*slot{}
	seq := 0
	for _, f := range facts {
		if f.ContextRef == "" {
			continue
		}
		local := f.XMLName.Local
		if strings.HasSuffix(local, "schemaRef") || strings.HasSuffix(local, "roleRef") ||
			strings.HasSuffix(local, "arcroleRef") || strings.HasSuffix(local, "linkbaseRef") ||
			strings.HasSuffix(local, "context") || strings.HasSuffix(local, "unit") {
			continue
		}
		prefix := ""
		if ns := f.XMLName.Space; ns != "" {
			prefix = prefixes[ns]
			if prefix == "" {
				prefix = ns[strings.LastIndex(ns, "/")+1:]
			}
		}
		concept := local
		if prefix != "" {
			concept = prefix + ":" + local
		}
		key := strings.Replace(concept, ":", "_", 1) + "_" + f.ContextRef
		if !strings.Contains(concept, ":") && strings.Contains(key, "_") {
			concept = key[:strings.Index(key, "_")]
		}

		value := ""
		if f.ValueStr != nil {
			value = strings.TrimSpace(*f.ValueStr)
		}
		fact := instFact{XBRLFact: XBRLFact{Concept: concept, ContextRef: f.ContextRef, Value: value, Decimals: f.Decimals}}
		if f.UnitRef != nil {
			fact.UnitRef = *f.UnitRef
		}
		if value != "" {
			if v, err := strconv.ParseFloat(value, 64); err == nil {
				fact.NumericValue = &v
			}
		}
		seq++
		if s, dup := seen[key]; dup {
			if s.count == 1 {
				// The first occurrence is re-keyed, which moves it here.
				out[s.index].seq = seq
				seq++
			}
			s.count++
		} else {
			seen[key] = &slot{index: len(out), count: 1}
		}
		fact.seq = seq
		out = append(out, fact)
	}
	instSortBySeq(out)
	return out
}

func instSortBySeq(facts []instFact) {
	// Insertion sort: only re-keyed facts are out of order.
	for i := 1; i < len(facts); i++ {
		for j := i; j > 0 && facts[j].seq < facts[j-1].seq; j-- {
			facts[j], facts[j-1] = facts[j-1], facts[j]
		}
	}
}

// instFiscalYearEnd is edgartools' fiscal_year_end_month/day from the last
// dei:CurrentFiscalYearEndDate (else dei:FiscalYearEnd) fact, "--MM-DD",
// defaulting to Dec 31. ok is false when the parsed month/day would make
// edgartools' fiscal enrichment raise (it then drops every period's fiscal
// info).
func instFiscalYearEnd(facts []instFact) (month, day int, ok bool) {
	dei := map[string]string{}
	for _, f := range facts {
		if local, found := strings.CutPrefix(f.Concept, "dei:"); found {
			dei[local] = f.Value
		}
	}
	fye, found := dei["CurrentFiscalYearEndDate"]
	if !found {
		fye, found = dei["FiscalYearEnd"]
	}
	month, day = 12, 31
	if found && fye != "" {
		s := strings.TrimPrefix(fye, "--")
		if m, d, cut := strings.Cut(s, "-"); cut && instIsDigits(m) && instIsDigits(d) {
			month, _ = strconv.Atoi(m)
			day, _ = strconv.Atoi(d)
		}
	}
	if month < 1 || month > 12 || day < 1 {
		return month, day, false
	}
	return month, day, true
}

func instIsDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// instFiscalInfo is edgartools' _enrich_periods_with_fiscal_info for the
// context's period.
func instFiscalInfo(ctx *instanceContext, fyMonth, fyDay int) (*int, string) {
	switch ctx.periodType {
	case "instant":
		d, err := time.Parse(time.DateOnly, ctx.instant)
		if err != nil {
			return nil, ""
		}
		fy := instFiscalYearForDate(d, fyMonth, fyDay)
		return &fy, ""
	case "duration":
		start, err1 := time.Parse(time.DateOnly, ctx.start)
		end, err2 := time.Parse(time.DateOnly, ctx.end)
		if err1 != nil || err2 != nil {
			return nil, ""
		}
		fy := instFiscalYearForDate(end, fyMonth, fyDay)
		days := int(end.Sub(start).Hours() / 24)
		period := ""
		switch {
		case days >= 350 && days <= 380:
			period = "FY"
		case days >= 260 && days <= 290:
			period = "YTD9"
		case days >= 170 && days <= 200:
			period = "YTD6"
		case days >= 85 && days <= 95:
			period = instQuarterForDate(end, fyMonth)
		}
		return &fy, period
	}
	return nil, ""
}

// instFiscalYearForDate: the fiscal year is named by the calendar year it ends in.
func instFiscalYearForDate(d time.Time, fyMonth, fyDay int) int {
	lastDay := time.Date(d.Year(), time.Month(fyMonth)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	fyEnd := time.Date(d.Year(), time.Month(fyMonth), min(fyDay, lastDay), 0, 0, 0, 0, time.UTC)
	if d.After(fyEnd) {
		return d.Year() + 1
	}
	return d.Year()
}

// instQuarterForDate counts quarters from the fiscal year start; an end date in
// the first week of a month belongs to the previous month (52/53-week years).
func instQuarterForDate(end time.Time, fyMonth int) string {
	month := int(end.Month())
	if end.Day() <= 7 {
		if month == 1 {
			month = 12
		} else {
			month--
		}
	}
	offset := ((month-fyMonth-1)%12 + 12) % 12
	return "Q" + strconv.Itoa(offset/3+1)
}

// ErrNoXBRL is returned when a filing carries no XBRL instance document.
var ErrNoXBRL = errors.New("edgar: filing has no XBRL instance")
