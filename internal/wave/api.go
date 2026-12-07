// Package wave implements parsing, layout, canonical formatting, and SVG
// emission for .tgw waveform timing diagrams.
package wave

import (
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

// Doc is the parsed timing-diagram model.
type Doc = scan.Doc

// Parse parses a .tgw waveform diagram source into a Doc.
// A leading UTF-8 BOM is stripped internally and error offsets are adjusted
// relative to source.
func Parse(source string) (*Doc, *errs.Error) {
	norm, base := scan.StripBOM(source)
	doc, err := parseNative(norm)
	if err != nil {
		err.Offset += base
		return nil, err
	}
	return doc, nil
}

// ComputeLayout compiles waveforms, measures path extents and node positions,
// and computes palette-independent canvas geometry for doc.
func ComputeLayout(doc *Doc) (*Layout, *errs.Error) {
	if doc == nil {
		return nil, errs.New(0, "nil waveform document")
	}
	return computeLayout(doc)
}

// WriteThemed writes a themed SVG for doc and layout into out[:0], returning
// the populated slice. On error, an empty slice is returned.
func WriteThemed(doc *Doc, layout *Layout, out []byte, indent uint8, s *scheme.Scheme) ([]byte, *errs.Error) {
	out = out[:0]
	if doc == nil || layout == nil {
		return out, errs.New(0, "nil waveform document or layout")
	}
	if s == nil {
		s = &scheme.Light
	}
	res, err := writeThemed(doc, layout, out, indent, s)
	if err != nil {
		return out[:0], err
	}
	return res, nil
}

// Format formats doc as canonical .tgw text, preserving comments.
func Format(doc *Doc) string {
	if doc == nil {
		return ""
	}
	return formatDoc(doc)
}
