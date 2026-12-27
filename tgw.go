// Package tgw renders native .tgw timing diagrams, ASM charts, HLS schedules,
// and gate netlists to SVG, and reprints canonical .tgw source.
package tgw

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave/internal/asm"
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/gtl"
	"github.com/eaSyMaxSU/TheGreatWave/internal/hls"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
	"github.com/eaSyMaxSU/TheGreatWave/internal/wave"
	"github.com/eaSyMaxSU/TheGreatWave/internal/width"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

// Version is the release version reported by the CLI, library and MCP server.
const Version = "1.1.0"

// Error is a structured parse or render error with a byte offset into the input source.
type Error = errs.Error

// Scheme holds named colors for one appearance.
type Scheme = scheme.Scheme

// Light and Dark are the built-in SVG color palettes.
var (
	Light = scheme.Light
	Dark  = scheme.Dark

	// defaultLight is an immutable snapshot used for default renders so
	// mutations to exported Light or scheme.Light cannot affect or race
	// with default renders.
	defaultLight = scheme.Light
)

type diagramKind uint8

const (
	kindWave diagramKind = iota
	kindAsm
	kindHls
	kindGtl
)

// TextWidth estimates the rendered advance of s at font size in pixels.
func TextWidth(s string, size float64) float64 {
	return width.TextWidth(s, size)
}

// Render parses source and renders it into a compact light SVG document.
func Render(source string) (string, error) {
	d, err := Parse(source)
	if err != nil {
		return "", err
	}
	return d.Render()
}

// RenderInto clears *out and writes a compact light SVG document into it.
// On error, *out is cleared to an empty slice.
func RenderInto(source string, out *[]byte) error {
	return RenderOpts(source, out, 0)
}

// RenderOpts clears *out and writes a light SVG document indented by indent spaces.
// On error, *out is cleared to an empty slice.
func RenderOpts(source string, out *[]byte, indent uint8) error {
	return RenderThemed(source, out, indent, &defaultLight)
}

// RenderThemed clears *out and writes a themed SVG document into it.
// On error, *out is cleared to an empty slice.
func RenderThemed(source string, out *[]byte, indent uint8, s *Scheme) error {
	if out == nil {
		return errs.New(0, "nil output buffer")
	}
	*out = (*out)[:0]
	d, err := Parse(source)
	if err != nil {
		return err
	}
	return d.RenderThemed(out, indent, s)
}

// ToTGW reprints source as canonical, human-readable .tgw text.
func ToTGW(source string) (string, error) {
	d, err := Parse(source)
	if err != nil {
		return "", err
	}
	return d.ToTGW(), nil
}

// Diagram is an owned parsed diagram whose layout is computed lazily on first
// render and reused across later concurrent renders with any palette.
type Diagram struct {
	kind       diagramKind
	offsetBase int

	waveDoc    *wave.Doc
	waveOnce   sync.Once
	waveLayout *wave.Layout
	waveErr    *errs.Error

	asmChart *asm.Chart
	asmOnce  sync.Once
	asmScene *asm.Scene

	hlsSched *hls.Schedule
	hlsOnce  sync.Once
	hlsScene *hls.Scene

	gtlNet   *gtl.Netlist
	gtlOnce  sync.Once
	gtlScene *gtl.Scene
}

func hasDirectivePrefix(line, prefix string) bool {
	if !strings.HasPrefix(line, prefix) {
		return false
	}
	rest := line[len(prefix):]
	if len(rest) == 0 {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsSpace(r)
}

func adjustError(err *errs.Error, base int) *errs.Error {
	if err == nil {
		return nil
	}
	adjusted := *err
	adjusted.Offset += base
	return &adjusted
}

func firstInvalidUTF8(s string) int {
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, w := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && w == 1 {
			return i
		}
		i += w
	}
	return len(s)
}

// Parse parses any of the four .tgw diagram types without borrowing source.
// Rendering may still reject out-of-range timing geometry on the first render.
func Parse(source string) (*Diagram, error) {
	if !utf8.ValidString(source) {
		return nil, errs.New(firstInvalidUTF8(source), "input is not valid UTF-8").With("input.invalid_utf8", "Encode the diagram as UTF-8.")
	}
	// Strip at most one leading UTF-8 BOM for header dispatch, then pass raw
	// source to each engine parser (which strips at most one BOM itself and
	// adjusts parse error offsets). This prevents double-BOM stripping on
	// inputs starting with two BOMs while keeping d.offsetBase for delayed
	// layout/render errors.
	normalized, offsetBase := scan.StripBOM(source)
	if first, ok := scan.FirstCodeLine(normalized); ok {
		switch {
		case hasDirectivePrefix(first, "@gtl"):
			net, err := gtl.Parse(source)
			if err != nil {
				return nil, err
			}
			return &Diagram{kind: kindGtl, offsetBase: offsetBase, gtlNet: net}, nil
		case hasDirectivePrefix(first, "@hls"):
			sched, err := hls.Parse(source)
			if err != nil {
				return nil, err
			}
			return &Diagram{kind: kindHls, offsetBase: offsetBase, hlsSched: sched}, nil
		case hasDirectivePrefix(first, "@asm"):
			chart, err := asm.Parse(source)
			if err != nil {
				return nil, err
			}
			return &Diagram{kind: kindAsm, offsetBase: offsetBase, asmChart: chart}, nil
		}
	}
	doc, err := wave.Parse(source)
	if err != nil {
		return nil, err
	}
	return &Diagram{kind: kindWave, offsetBase: offsetBase, waveDoc: doc}, nil
}

// Render renders a compact light SVG, reusing this diagram's layout.
func (d *Diagram) Render() (string, error) {
	var out []byte
	if err := d.RenderInto(&out); err != nil {
		return "", err
	}
	return string(out), nil
}

// RenderInto replaces *out with a compact light SVG, clearing *out on error.
func (d *Diagram) RenderInto(out *[]byte) error {
	return d.RenderThemed(out, 0, &defaultLight)
}

// RenderOpts replaces *out with a light SVG indented by indent spaces, clearing *out on error.
func (d *Diagram) RenderOpts(out *[]byte, indent uint8) error {
	return d.RenderThemed(out, indent, &defaultLight)
}

// RenderThemed replaces *out with a themed SVG without re-parsing or re-laying out.
// Safe for concurrent calls with separate destination slices. On error, *out is empty
// and error offsets refer to the original source (including any leading UTF-8 BOM).
func (d *Diagram) RenderThemed(out *[]byte, indent uint8, s *Scheme) error {
	if out == nil {
		return errs.New(0, "nil output buffer")
	}
	*out = (*out)[:0]
	if d == nil {
		return errs.New(0, "nil diagram")
	}
	if s == nil {
		s = &defaultLight
	}

	var buf []byte
	var err *errs.Error

	switch d.kind {
	case kindWave:
		d.waveOnce.Do(func() {
			layout, lerr := wave.ComputeLayout(d.waveDoc)
			if lerr != nil {
				d.waveErr = adjustError(lerr, d.offsetBase)
				return
			}
			d.waveLayout = layout
		})
		if d.waveErr != nil {
			*out = (*out)[:0]
			return adjustError(d.waveErr, 0)
		}
		buf, err = wave.WriteThemed(d.waveDoc, d.waveLayout, *out, indent, s)
		if err != nil {
			*out = (*out)[:0]
			return adjustError(err, d.offsetBase)
		}
	case kindAsm:
		d.asmOnce.Do(func() {
			d.asmScene = asm.ComputeLayout(d.asmChart)
		})
		buf, err = asm.Write(d.asmChart, d.asmScene, *out, indent, s)
		if err != nil {
			*out = (*out)[:0]
			return adjustError(err, d.offsetBase)
		}
	case kindHls:
		d.hlsOnce.Do(func() {
			d.hlsScene = hls.ComputeLayout(d.hlsSched)
		})
		buf, err = hls.Write(d.hlsSched, d.hlsScene, *out, indent, s)
		if err != nil {
			*out = (*out)[:0]
			return adjustError(err, d.offsetBase)
		}
	case kindGtl:
		d.gtlOnce.Do(func() {
			d.gtlScene = gtl.ComputeLayout(d.gtlNet)
		})
		buf, err = gtl.Write(d.gtlNet, d.gtlScene, *out, indent, s)
		if err != nil {
			*out = (*out)[:0]
			return adjustError(err, d.offsetBase)
		}
	default:
		*out = (*out)[:0]
		return errs.New(0, "invalid diagram")
	}

	*out = buf
	return nil
}

// ToTGW reprints canonical .tgw source, preserving comments without re-parsing.
func (d *Diagram) ToTGW() string {
	if d == nil {
		return ""
	}
	switch d.kind {
	case kindWave:
		return wave.Format(d.waveDoc)
	case kindAsm:
		return asm.Format(d.asmChart)
	case kindHls:
		return hls.Format(d.hlsSched)
	case kindGtl:
		return gtl.Format(d.gtlNet)
	default:
		return ""
	}
}
