package edgar

import (
	"context"
	"fmt"
	"path"
	"strings"
)

// Document is one <DOCUMENT> of a filing's full submission text.
type Document struct {
	Sequence    string
	Type        string // declared <TYPE>, corrected from the extension for generic types
	Filename    string
	Description string
	Content     string // the innermost <PDF>/<XBRL>/<XML>/<TEXT> body, trimmed
}

// Submission is a filing's full submission text split into its documents.
type Submission struct {
	AccessionNo string
	Documents   []Document
}

// Submission fetches the full submission text of accessionNo (filed under
// cik — any CIK the filing is indexed under works) and splits it into
// documents, the way edgartools' Filing.sgml() does.
func (c *Client) Submission(ctx context.Context, cik int, accessionNo string) (*Submission, error) {
	body, err := c.get(ctx, fmt.Sprintf("/Archives/edgar/data/%d/%s.txt", cik, accessionNo))
	if err != nil {
		return nil, err
	}
	return ParseSubmission(accessionNo, string(body))
}

// ParseSubmission splits full submission text into documents.
func ParseSubmission(accessionNo, text string) (*Submission, error) {
	sub := &Submission{AccessionNo: accessionNo}
	pos := 0
	for {
		start := strings.Index(text[pos:], "<DOCUMENT>")
		if start < 0 {
			break
		}
		start += pos + len("<DOCUMENT>")
		end := strings.Index(text[start:], "</DOCUMENT>")
		if end < 0 {
			return nil, fmt.Errorf("edgar: %s: truncated submission (<DOCUMENT> without </DOCUMENT>)", accessionNo)
		}
		end += start
		raw := text[start:end]
		meta := raw
		if len(meta) > 500 {
			meta = meta[:500]
		}
		filename := tagValue(meta, "<FILENAME>")
		sub.Documents = append(sub.Documents, Document{
			Sequence:    tagValue(meta, "<SEQUENCE>"),
			Type:        documentType(filename, tagValue(meta, "<TYPE>")),
			Filename:    filename,
			Description: tagValue(meta, "<DESCRIPTION>"),
			Content:     innermostContent(raw),
		})
		pos = end + len("</DOCUMENT>")
	}
	if len(sub.Documents) == 0 {
		return nil, fmt.Errorf("edgar: %s: no documents in submission text", accessionNo)
	}
	return sub, nil
}

// PrimaryXML is the content of the primary document (sequence 1) when it is
// an .xml file, else "" (a paper or HTML-only filing) — Filing.xml().
func (s *Submission) PrimaryXML() string {
	for _, d := range s.Documents {
		if d.Sequence == "1" && path.Ext(d.Filename) == ".xml" {
			return d.Content
		}
	}
	return ""
}

// Find returns the first document of the given type whose filename ends in
// ext (case-insensitive), e.g. the 13F "INFORMATION TABLE" .xml.
func (s *Submission) Find(docType, ext string) (Document, bool) {
	for _, d := range s.Documents {
		if d.Type == docType && strings.HasSuffix(strings.ToLower(d.Filename), ext) {
			return d, true
		}
	}
	return Document{}, false
}

func tagValue(meta, tag string) string {
	i := strings.Index(meta, tag)
	if i < 0 {
		return ""
	}
	v := meta[i+len(tag):]
	if nl := strings.IndexByte(v, '\n'); nl >= 0 {
		v = v[:nl]
	}
	return strings.TrimSpace(v)
}

// innermostContent is edgartools get_content_between_tags: the body of the
// first of PDF, XBRL, XML, TEXT that is present, trimmed.
func innermostContent(raw string) string {
	for _, tag := range []string{"PDF", "XBRL", "XML", "TEXT"} {
		open, close := "<"+tag+">", "</"+tag+">"
		i := strings.Index(raw, open)
		if i < 0 {
			continue
		}
		rest := raw[i+len(open):]
		j := strings.Index(rest, close)
		if j < 0 {
			continue
		}
		return strings.TrimSpace(rest[:j])
	}
	return ""
}

// documentType is edgartools get_document_type: generic declared types are
// replaced by the file extension.
func documentType(filename, declared string) string {
	switch strings.ToUpper(declared) {
	case "XML", "HTML", "PDF", "HTM", "JS", "CSS", "ZIP", "XLS", "XSLX", "JSON":
		ext := strings.ToUpper(strings.TrimPrefix(path.Ext(filename), "."))
		if ext == "HTM" || ext == "HTML" {
			return "HTML"
		}
		return ext
	}
	return declared
}
