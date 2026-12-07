// Package scan defines the timing-diagram model types and shared scanning,
// comment, tokenization, BOM, and header-dispatch helpers used across all
// diagram parsers.
package scan

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
)

// Shared timing-diagram layout geometry constants (from src/lib.rs).
const (
	XS     int64 = 20
	YS     int64 = 20
	YO     int64 = 36
	YM     int64 = 15
	Y0     int64 = 5
	XLabel int64 = 6
	TGO    int64 = -10
)

// Doc is the parsed timing-diagram model shared by the parser, formatter, and SVG emitter.
type Doc struct {
	Lanes   []Lane
	Groups  []Group
	Edges   []Edge
	Head    Cap
	Foot    Cap
	HScale  int32
	XMin    int64
	XMaxCfg int64
	Marks   bool
	ArcFont float64
	HasGaps bool
	Gaps    string
	Notes   Notes
}

// NewDoc returns a Doc initialized with the default timing-diagram settings.
func NewDoc() *Doc {
	return &Doc{
		HScale:  1,
		XMaxCfg: 1_000_000_000_000,
		Marks:   true,
		ArcFont: 11.0,
	}
}

// Notes preserves comments attached to directives and document boundaries.
type Notes struct {
	HasWvf    bool
	Wvf       Remark
	Title     Remark
	Footer    Remark
	Tick      Remark
	Tock      Remark
	FootTick  Remark
	FootTock  Remark
	Every     Remark
	FootEvery Remark
	Scale     Remark
	Bounds    Remark
	Grid      Remark
	ArcFont   Remark
	Gaps      Remark
	Empty     Remark
	End       []string
}

// Remark holds comment lines preceding a construct and an optional trailing comment.
type Remark struct {
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// IsEmpty reports whether the remark has neither leading nor trailing comments.
func (r Remark) IsEmpty() bool {
	return len(r.Leading) == 0 && !r.HasTrailing
}

// Edge represents an @edge timing annotation between two named nodes.
type Edge struct {
	From        string
	To          string
	Shape       string
	Label       string
	Offset      int
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// BodyKind identifies the kind of body on a timing lane.
type BodyKind uint8

const (
	BodyNone BodyKind = iota
	BodyWave
	BodyPath
)

// Body holds a lane's waveform string or analog path data.
type Body struct {
	Kind BodyKind
	Text string
}

// Lane represents one signal or spacer row in a timing diagram.
type Lane struct {
	Name        string
	Body        Body
	Data        []string
	Period      float64
	Phase       float64
	HasNode     bool
	Node        string
	NodeAt      int
	HasOver     bool
	Over        string
	HasUnder    bool
	Under       string
	Indent      int64
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// Group represents a @group ... @end container around a slice of lanes.
type Group struct {
	X              int64
	Y              int64
	Height         int64
	HasName        bool
	Name           string
	Leading        []string
	Trailing       string
	HasTrailing    bool
	EndLeading     []string
	EndTrailing    string
	HasEndTrailing bool
}

// TickKind distinguishes off, numeric series, and explicit tick labels.
type TickKind uint8

const (
	TickOff TickKind = iota
	TickSeries
	TickLabels
)

// Tick configures tick or tock labels along the top or bottom caption.
type Tick struct {
	Kind   TickKind
	Offset float64
	Step   float64
	DP     int
	Fixed  bool
	Labels []string
}

// Cap configures the header or footer text and tick/tock rulers.
type Cap struct {
	HasText bool
	Text    string
	Tick    Tick
	Tock    Tick
	Every   float64
}

// Slot is one cycle entry parsed from a lane's node= string.
type Slot struct {
	Skip bool
	Name string
}

// SlotError reports an invalid node= specification at a byte offset relative to the node string.
type SlotError struct {
	Rel     int
	Message string
}

// NodeSlots parses a node= specification: '.' skips a cycle, '[name]' is one word,
// and any other character is a single-rune node name.
func NodeSlots(node string) ([]Slot, *SlotError) {
	var slots []Slot
	rest := node
	rel := 0
	for len(rest) > 0 {
		ch, width := utf8.DecodeRuneInString(rest)
		if ch == '.' {
			slots = append(slots, Slot{Skip: true})
			rest = rest[width:]
			rel += width
			continue
		}
		if ch == '[' {
			start := rel
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return nil, &SlotError{
					Rel:     start,
					Message: "unclosed '[' in node",
				}
			}
			name := strings.TrimSpace(rest[1:end])
			if len(name) == 0 {
				return nil, &SlotError{
					Rel:     start,
					Message: "empty node name",
				}
			}
			if !IsWord(name) {
				return nil, &SlotError{
					Rel:     start,
					Message: "node name " + formatRustDebug(name) + " must be letters, digits, or underscore",
				}
			}
			slots = append(slots, Slot{Name: name})
			consumed := end + 1
			rest = rest[consumed:]
			rel += consumed
			continue
		}
		if ch == ']' {
			return nil, &SlotError{
				Rel:     rel,
				Message: "unexpected ']' in node",
			}
		}
		slots = append(slots, Slot{Name: rest[:width]})
		rest = rest[width:]
		rel += width
	}
	return slots, nil
}

func formatRustDebug(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case 0:
			b.WriteString(`\0`)
		default:
			if unicode.IsPrint(r) {
				b.WriteRune(r)
			} else {
				b.WriteString(`\u{`)
				b.WriteString(strconv.FormatInt(int64(r), 16))
				b.WriteByte('}')
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// IsWord reports whether name is non-empty and consists solely of letters,
// numbers, or underscores.
func IsWord(name string) bool {
	if len(name) == 0 {
		return false
	}
	for _, r := range name {
		if !(unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_') {
			return false
		}
	}
	return true
}

func isEdgeName(name string) bool {
	if len(name) == 0 {
		return false
	}
	first, w := utf8.DecodeRuneInString(name)
	if w == len(name) {
		return !unicode.IsSpace(first)
	}
	return IsWord(name)
}

// EdgeShapes lists all recognized @edge connectors, ordered consistently with Rust.
var EdgeShapes = []string{
	"<-|->", "<-|>", "<-~>", "<~->", "<|->", "-|->", "<->", "-~>", "~->", "-|>", "|->", "<~>",
	"-|-", "->", "~>", "-~", "~-", "-|", "|-", "+", "-", "~",
}

// ParseEdge parses an @edge specification such as "a~>b delay".
func ParseEdge(text string, offset int) (Edge, *errs.Error) {
	text = strings.TrimSpace(text)
	if len(text) == 0 {
		return Edge{}, errs.New(offset, "@edge needs two nodes and a connector, for example a~>b label")
	}
	head := text
	rest := ""
	for i, r := range text {
		if unicode.IsSpace(r) {
			head = text[:i]
			rest = strings.TrimLeftFunc(text[i:], unicode.IsSpace)
			break
		}
	}
	label := edgeLabel(rest)
	from, shape, to, msg := splitConnector(head)
	if msg != "" {
		return Edge{}, errs.New(offset, msg)
	}
	return Edge{
		From:   from,
		To:     to,
		Shape:  shape,
		Label:  label,
		Offset: offset,
	}, nil
}

func edgeLabel(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 {
		quote := raw[0]
		if (quote == '"' || quote == '\'') && raw[len(raw)-1] == quote {
			inner := raw[1 : len(raw)-1]
			if strings.IndexByte(inner, quote) < 0 {
				return inner
			}
		}
	}
	return raw
}

func splitConnector(head string) (from, shape, to, errMsg string) {
	foundBest := false
	bestLen := 0
	bestAt := 0
	bestShape := ""
	for _, s := range EdgeShapes {
		pos := 0
		for pos < len(head) {
			idx := strings.Index(head[pos:], s)
			if idx < 0 {
				break
			}
			index := pos + idx
			left := head[:index]
			right := head[index+len(s):]
			if isEdgeName(left) && isEdgeName(right) {
				if !foundBest || len(s) > bestLen || (len(s) == bestLen && index < bestAt) {
					foundBest = true
					bestLen = len(s)
					bestAt = index
					bestShape = s
				}
			}
			step := len(s)
			if step < 1 {
				step = 1
			}
			pos = index + step
		}
	}
	if foundBest {
		return head[:bestAt], bestShape, head[bestAt+len(bestShape):], ""
	}
	r1, w1 := utf8.DecodeRuneInString(head)
	if w1 > 0 && !(r1 == utf8.RuneError && w1 == 1) && w1 < len(head) {
		r2, w2 := utf8.DecodeRuneInString(head[w1:])
		if !(r2 == utf8.RuneError && w2 == 1) && w1+w2 == len(head) {
			return head[:w1], "", head[w1:], ""
		}
	}
	return "", "", "", "unknown connector in `" + head + "`; expected a name, one of " +
		strings.Join(EdgeShapes, " ") + ", and a name"
}
