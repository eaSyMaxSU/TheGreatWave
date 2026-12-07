package wave

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
)

type colAlign struct {
	at    int
	width int
}

func formatDoc(doc *Doc) string {
	var out strings.Builder

	var wvfNote scan.Remark
	if doc.Notes.HasWvf {
		wvfNote = doc.Notes.Wvf
	}
	writeDirectiveLine(&out, wvfNote, "@wvf")
	writeCapFormat(&out, &doc.Head, false, doc.XMin, &doc.Notes)
	writeCapFormat(&out, &doc.Foot, true, doc.XMin, &doc.Notes)

	if doc.HScale != 1 || !doc.Notes.Scale.IsEmpty() {
		writeDirectiveLine(&out, doc.Notes.Scale, fmt.Sprintf("@scale %d", doc.HScale))
	}
	if doc.XMin != 0 || doc.XMaxCfg != 1_000_000_000_000 || !doc.Notes.Bounds.IsEmpty() {
		writeDirectiveLine(&out, doc.Notes.Bounds, fmt.Sprintf("@bounds %d %d", doc.XMin/2, doc.XMaxCfg/2))
	}
	if !doc.Marks || !doc.Notes.Grid.IsEmpty() {
		gridLine := "@grid on"
		if !doc.Marks {
			gridLine = "@grid off"
		}
		writeDirectiveLine(&out, doc.Notes.Grid, gridLine)
	}
	if doc.ArcFont != 11.0 || !doc.Notes.ArcFont.IsEmpty() {
		writeDirectiveLine(&out, doc.Notes.ArcFont, "@arc-font "+formatFloat(doc.ArcFont))
	}
	if doc.HasGaps {
		var line strings.Builder
		line.WriteString("@gaps ")
		writeFormatValue(&line, doc.Gaps, false)
		writeDirectiveLine(&out, doc.Notes.Gaps, line.String())
	} else if !doc.Notes.Gaps.IsEmpty() {
		writeDirectiveLine(&out, doc.Notes.Gaps, "@gaps")
	}
	if out.Len() > 0 && (len(doc.Lanes) > 0 || len(doc.Groups) > 0) {
		out.WriteByte('\n')
	}

	groups := make([]*scan.Group, len(doc.Groups))
	for i := range doc.Groups {
		groups[i] = &doc.Groups[i]
	}
	slices.SortStableFunc(groups, func(a, b *scan.Group) int {
		if a.Y != b.Y {
			if a.Y < b.Y {
				return -1
			}
			return 1
		}
		if a.X != b.X {
			if a.X < b.X {
				return -1
			}
			return 1
		}
		if a.Height != b.Height {
			if b.Height < a.Height {
				return -1
			}
			return 1
		}
		return 0
	})

	next := 0
	var open []*scan.Group
	var columns []colAlign

	for row := 0; row <= len(doc.Lanes); row++ {
		for len(open) > 0 && open[len(open)-1].Y+open[len(open)-1].Height <= int64(row) {
			g := open[len(open)-1]
			open = open[:len(open)-1]
			writeFormatEnd(&out, len(open), g)
		}
		for next < len(groups) && groups[next].Y <= int64(row) {
			g := groups[next]
			next++
			writeFormatComments(&out, len(open), g.Leading)
			writeFormatIndent(&out, len(open))
			out.WriteString("@group")
			if g.HasName {
				out.WriteByte(' ')
				writeFormatValue(&out, g.Name, false)
			}
			writeFormatTrailing(&out, g.Trailing, g.HasTrailing)
			out.WriteByte('\n')
			if g.Height <= 0 {
				writeFormatEnd(&out, len(open), g)
			} else {
				open = append(open, g)
			}
		}
		if row < len(doc.Lanes) {
			lane := &doc.Lanes[row]
			writeFormatComments(&out, len(open), lane.Leading)
			writeFormatIndent(&out, len(open))
			if at, colW, ok := writeLaneLine(&out, lane); ok {
				columns = append(columns, colAlign{at: at, width: colW + len(open)*2})
			}
		}
	}
	for len(open) > 0 {
		g := open[len(open)-1]
		open = open[:len(open)-1]
		writeFormatEnd(&out, len(open), g)
	}
	if len(doc.Lanes) == 0 {
		writeFormatComments(&out, 0, doc.Notes.Empty.Leading)
		out.WriteString("@empty")
		writeFormatTrailing(&out, doc.Notes.Empty.Trailing, doc.Notes.Empty.HasTrailing)
		out.WriteByte('\n')
	}
	if len(doc.Edges) > 0 {
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		for i := range doc.Edges {
			writeFormatEdge(&out, &doc.Edges[i])
		}
	}
	writeFormatComments(&out, 0, doc.Notes.End)

	raw := out.String()
	maxW := 0
	for _, c := range columns {
		if c.width > maxW {
			maxW = c.width
		}
	}
	if maxW > 40 {
		maxW = 40
	}
	var aligned strings.Builder
	aligned.Grow(len(raw) + len(columns)*4)
	prev := 0
	for _, c := range columns {
		aligned.WriteString(raw[prev:c.at])
		for pad := maxW - c.width; pad > 0; pad-- {
			aligned.WriteByte(' ')
		}
		prev = c.at
	}
	aligned.WriteString(raw[prev:])
	return aligned.String()
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func writeFormatIndent(out *strings.Builder, depth int) {
	for i := 0; i < depth; i++ {
		out.WriteString("  ")
	}
}

func writeQuoted(out *strings.Builder, val string) {
	out.WriteByte('"')
	for _, r := range val {
		switch r {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r >= 0 && r <= 0x1f {
				fmt.Fprintf(out, `\u%04x`, r)
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
}

func writeFormatValue(out *strings.Builder, text string, token bool) {
	needsQuotes := len(text) == 0 ||
		strings.TrimSpace(text) != text ||
		strings.HasPrefix(text, "@") ||
		strings.Contains(text, "=>")
	if !needsQuotes {
		for _, r := range text {
			if unicode.IsControl(r) || r == '#' || r == '\'' || r == '"' || r == '\\' || r == ';' || r == ':' ||
				(token && unicode.IsSpace(r)) {
				needsQuotes = true
				break
			}
		}
	}
	if needsQuotes {
		writeQuoted(out, text)
	} else {
		out.WriteString(text)
	}
}

func writeDirectiveLine(out *strings.Builder, remark scan.Remark, line string) {
	writeFormatComments(out, 0, remark.Leading)
	out.WriteString(line)
	writeFormatTrailing(out, remark.Trailing, remark.HasTrailing)
	out.WriteByte('\n')
}

func writeFormatComments(out *strings.Builder, depth int, comments []string) {
	for _, comment := range comments {
		writeFormatIndent(out, depth)
		out.WriteByte('#')
		if len(comment) > 0 {
			out.WriteByte(' ')
			out.WriteString(comment)
		}
		out.WriteByte('\n')
	}
}

func writeFormatTrailing(out *strings.Builder, trailing string, has bool) {
	if has {
		out.WriteString(" #")
		if len(trailing) > 0 {
			out.WriteByte(' ')
			out.WriteString(trailing)
		}
	}
}

func writeFormatEnd(out *strings.Builder, depth int, g *scan.Group) {
	writeFormatComments(out, depth, g.EndLeading)
	writeFormatIndent(out, depth)
	out.WriteString("@end")
	writeFormatTrailing(out, g.EndTrailing, g.HasEndTrailing)
	out.WriteByte('\n')
}

func writeFormatEdge(out *strings.Builder, edge *scan.Edge) {
	writeFormatComments(out, 0, edge.Leading)
	out.WriteString("@edge ")
	out.WriteString(edge.From)
	out.WriteString(edge.Shape)
	out.WriteString(edge.To)
	if len(edge.Label) > 0 {
		out.WriteByte(' ')
		if edgeLabelNeedsQuotes(edge.Label) {
			writeQuoted(out, edge.Label)
		} else {
			out.WriteString(edge.Label)
		}
	}
	writeFormatTrailing(out, edge.Trailing, edge.HasTrailing)
	out.WriteByte('\n')
}

func edgeLabelNeedsQuotes(text string) bool {
	if strings.TrimSpace(text) != text ||
		strings.HasPrefix(text, "@") ||
		strings.HasPrefix(text, "\"") ||
		strings.HasPrefix(text, "'") ||
		strings.ContainsRune(text, '#') {
		return true
	}
	for _, r := range text {
		if unicode.IsControl(r) || r == '"' || r == '\'' || r == '\\' || r == ';' || r == ':' {
			return true
		}
	}
	return false
}

func writeCapFormat(out *strings.Builder, c *scan.Cap, foot bool, xmin int64, notes *scan.Notes) {
	var (
		textName  string
		textNote  scan.Remark
		tickName  string
		tickNote  scan.Remark
		tockName  string
		tockNote  scan.Remark
		everyName string
		everyNote scan.Remark
	)
	if foot {
		textName, textNote = "footer", notes.Footer
		tickName, tickNote = "foot-tick", notes.FootTick
		tockName, tockNote = "foot-tock", notes.FootTock
		everyName, everyNote = "foot-every", notes.FootEvery
	} else {
		textName, textNote = "title", notes.Title
		tickName, tickNote = "tick", notes.Tick
		tockName, tockNote = "tock", notes.Tock
		everyName, everyNote = "every", notes.Every
	}

	if c.HasText {
		var line strings.Builder
		line.WriteByte('@')
		line.WriteString(textName)
		line.WriteByte(' ')
		writeFormatValue(&line, c.Text, false)
		writeDirectiveLine(out, textNote, line.String())
	} else if !textNote.IsEmpty() {
		writeDirectiveLine(out, textNote, "@"+textName)
	}
	writeTicksFormat(out, tickName, &c.Tick, xmin, tickNote)
	writeTicksFormat(out, tockName, &c.Tock, xmin, tockNote)
	if c.Every != 0.0 || !everyNote.IsEmpty() {
		writeDirectiveLine(out, everyNote, "@"+everyName+" "+formatFloat(c.Every))
	}
}

func writeTicksFormat(out *strings.Builder, name string, tk *scan.Tick, xmin int64, remark scan.Remark) {
	switch tk.Kind {
	case scan.TickOff:
		if !remark.IsEmpty() {
			writeDirectiveLine(out, remark, "@"+name+" off")
		}
	case scan.TickLabels:
		writeFormatComments(out, 0, remark.Leading)
		out.WriteByte('@')
		out.WriteString(name)
		for _, lbl := range tk.Labels {
			out.WriteByte(' ')
			writeQuoted(out, lbl)
		}
		writeFormatTrailing(out, remark.Trailing, remark.HasTrailing)
		out.WriteByte('\n')
	case scan.TickSeries:
		start := tk.Offset
		if math.Abs(tk.Step-1.0) < 1e-9 && tk.DP == 0 {
			start = tk.Offset - float64(xmin)/2.0
		}
		writeFormatComments(out, 0, remark.Leading)
		out.WriteByte('@')
		out.WriteString(name)
		out.WriteByte(' ')
		out.WriteString(formatFloat(start))
		if tk.Fixed || tk.Step != 1.0 || tk.DP != 0 {
			padded := strconv.FormatFloat(tk.Step, 'f', tk.DP, 64)
			spelling := formatFloat(tk.Step)
			if parsed, err := strconv.ParseFloat(padded, 64); err == nil && parsed == tk.Step {
				spelling = padded
			}
			out.WriteByte(' ')
			out.WriteString(spelling)
		}
		writeFormatTrailing(out, remark.Trailing, remark.HasTrailing)
		out.WriteByte('\n')
	}
}

func writeLaneLine(out *strings.Builder, lane *scan.Lane) (int, int, bool) {
	spacer := lane.Name == " " &&
		lane.Body.Kind == scan.BodyNone &&
		len(lane.Data) == 0 &&
		lane.Period == 1.0 &&
		lane.Phase == 0.0 &&
		!lane.HasNode &&
		!lane.HasOver &&
		!lane.HasUnder
	if spacer {
		out.WriteString("---")
		writeFormatTrailing(out, lane.Trailing, lane.HasTrailing)
		out.WriteByte('\n')
		return 0, 0, false
	}

	nameStart := out.Len()
	writeFormatValue(out, lane.Name, false)
	out.WriteByte(':')
	hasCol := lane.Body.Kind != scan.BodyNone || len(lane.Data) > 0
	var colAt, colWidth int
	if hasCol {
		colAt = out.Len()
		// Note: out.String()[nameStart:] allocates a copy if we aren't careful,
		// so measure from what we wrote? Actually strings.Builder.String() in Go
		// shares the underlying buffer with zero allocation!
		colWidth = utf8.RuneCountInString(out.String()[nameStart:])
	}

	switch lane.Body.Kind {
	case scan.BodyWave:
		out.WriteByte(' ')
		writeFormatValue(out, lane.Body.Text, false)
	case scan.BodyPath:
		out.WriteString(" path ")
		writeFormatValue(out, lane.Body.Text, false)
	}
	if len(lane.Data) > 0 {
		out.WriteString(" =>")
		for _, lbl := range lane.Data {
			out.WriteByte(' ')
			writeFormatValue(out, lbl, true)
		}
	}
	if lane.Period != 1.0 {
		out.WriteString(" ; period=")
		out.WriteString(formatFloat(lane.Period))
	}
	if lane.Phase != 0.0 {
		out.WriteString(" ; phase=")
		out.WriteString(formatFloat(lane.Phase))
	}
	if lane.HasNode {
		out.WriteString(" ; node=")
		writeFormatValue(out, lane.Node, false)
	}
	if lane.HasOver {
		out.WriteString(" ; over=")
		writeFormatValue(out, lane.Over, false)
	}
	if lane.HasUnder {
		out.WriteString(" ; under=")
		writeFormatValue(out, lane.Under, false)
	}
	writeFormatTrailing(out, lane.Trailing, lane.HasTrailing)
	out.WriteByte('\n')
	return colAt, colWidth, hasCol
}
