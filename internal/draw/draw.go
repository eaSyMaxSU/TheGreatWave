// Package draw provides SVG primitives shared across diagram emitters:
// framed cards, rounded orthogonal wires, junction dots, arrowheads, and labels.
//
// Every rectangle and polygon sits on whole pixels. A wire is a 2px stroke
// centered on an integer coordinate.
package draw

import (
	"math"
	"slices"

	"github.com/eaSyMaxSU/TheGreatWave/internal/svgw"
	"github.com/eaSyMaxSU/TheGreatWave/internal/width"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

// Font is the system sans-serif stack written to the root <svg>.
const Font = "Inter, system-ui, -apple-system, BlinkMacSystemFont, Segoe UI, sans-serif"

// WireWidth is the stroke width of an orthogonal wire in pixels.
const WireWidth int64 = 2

// Point is an integer pixel coordinate.
type Point struct {
	X int64
	Y int64
}

// Begin writes the root <svg>, paper background, and translated plot group.
// It returns the updated buffer and the 3 byte offsets of the document-scoped IDs.
func Begin(
	out []byte,
	class string,
	w, h, margin int64,
	plot Point,
	title, desc string,
	s *scheme.Scheme,
) ([]byte, [3]int) {
	out = append(out, `<svg xmlns="http://www.w3.org/2000/svg" class="`...)
	out = append(out, class...)
	out = append(out, `" role="img" aria-labelledby="`...)
	off0 := len(out)
	out = append(out, `diagram-title" width="`...)
	out = svgw.AppendI64(out, w)
	out = append(out, `" height="`...)
	out = svgw.AppendI64(out, h)
	out = append(out, `" viewBox="0 0 `...)
	out = svgw.AppendI64(out, w)
	out = append(out, ' ')
	out = svgw.AppendI64(out, h)
	out = append(out, `" overflow="hidden" font-family="`...)
	out = append(out, Font...)
	out = append(out, `" font-size="12" fill="`...)
	out = append(out, s.Text...)
	out = append(out, `" stroke="none"><title id="`...)
	off1 := len(out)
	out = append(out, `diagram-title">`...)
	out = svgw.AppendEsc(out, title)
	out = append(out, `</title><desc>`...)
	out = svgw.AppendEsc(out, desc)
	out = append(out, `</desc><defs><clipPath id="`...)
	off2 := len(out)
	out = append(out, `plot-clip"><rect x="0" y="0" width="`...)
	out = svgw.AppendI64(out, plot.X)
	out = append(out, `" height="`...)
	out = svgw.AppendI64(out, plot.Y)
	out = append(out, `"/></clipPath></defs><rect width="`...)
	out = svgw.AppendI64(out, w)
	out = append(out, `" height="`...)
	out = svgw.AppendI64(out, h)
	out = append(out, `" fill="`...)
	out = append(out, s.Paper...)
	out = append(out, `"/><g transform="translate(`...)
	out = svgw.AppendI64(out, margin)
	out = append(out, ',')
	out = svgw.AppendI64(out, margin)
	out = append(out, `)">`...)
	return out, [3]int{off0, off1, off2}
}

// Finish closes the picture, scopes its IDs, and pretty-prints it when indent > 0.
func Finish(out []byte, idOffsets [3]int, indent uint8) []byte {
	out = append(out, `</g></svg>`...)
	out = svgw.ScopeFixedIDs(out, idOffsets[:])
	if indent > 0 {
		return svgw.Prettify(out, indent)
	}
	return out
}

// Rect appends a filled <rect> element if both w and h are positive.
func Rect(out []byte, x, y, w, h, rx int64, fill string) []byte {
	if w <= 0 || h <= 0 {
		return out
	}
	out = append(out, `<rect x="`...)
	out = svgw.AppendI64(out, x)
	out = append(out, `" y="`...)
	out = svgw.AppendI64(out, y)
	out = append(out, `" width="`...)
	out = svgw.AppendI64(out, w)
	out = append(out, `" height="`...)
	out = svgw.AppendI64(out, h)
	if rx > 0 {
		clamped := min(rx, min(w/2, h/2))
		out = append(out, `" rx="`...)
		out = svgw.AppendI64(out, clamped)
	}
	out = append(out, `" fill="`...)
	out = append(out, fill...)
	out = append(out, `"/>`...)
	return out
}

// Shadow appends a soft drop shadow nudged down 2px under a card.
func Shadow(out []byte, x, y, w, h, rx int64, s *scheme.Scheme) []byte {
	if w <= 0 || h <= 0 {
		return out
	}
	out = append(out, `<rect x="`...)
	out = svgw.AppendI64(out, x)
	out = append(out, `" y="`...)
	out = svgw.AppendI64(out, y+2)
	out = append(out, `" width="`...)
	out = svgw.AppendI64(out, w)
	out = append(out, `" height="`...)
	out = svgw.AppendI64(out, h)
	out = append(out, `" rx="`...)
	out = svgw.AppendI64(out, rx)
	out = append(out, `" fill="`...)
	out = append(out, s.Shadow...)
	out = append(out, `" fill-opacity="0.12"/>`...)
	return out
}

// Framed appends a card with a 1px border: an ink rectangle and a fill inset by 1px.
func Framed(out []byte, x, y, w, h, rx int64, ink, fill string) []byte {
	out = Rect(out, x, y, w, h, rx, ink)
	return Rect(out, x+1, y+1, w-2, h-2, max(rx-1, 0), fill)
}

// TextStyle configures a <text> element. Zero Weight or empty Fill omits those attributes.
type TextStyle struct {
	X      int64
	Y      int64
	Anchor string
	Size   int64
	Weight uint16
	Fill   string
}

// Text appends a <text> element with XML-escaped content.
func Text(out []byte, style TextStyle, value string) []byte {
	out = append(out, `<text x="`...)
	out = svgw.AppendI64(out, style.X)
	out = append(out, `" y="`...)
	out = svgw.AppendI64(out, style.Y)
	out = append(out, `" text-anchor="`...)
	out = append(out, style.Anchor...)
	out = append(out, `" font-size="`...)
	out = svgw.AppendI64(out, style.Size)
	out = append(out, '"')
	if style.Weight != 0 {
		out = append(out, ` font-weight="`...)
		out = svgw.AppendI64(out, int64(style.Weight))
		out = append(out, '"')
	}
	if style.Fill != "" {
		out = append(out, ` fill="`...)
		out = append(out, style.Fill...)
		out = append(out, '"')
	}
	out = append(out, ` xml:space="preserve">`...)
	out = svgw.AppendEsc(out, value)
	return append(out, `</text>`...)
}

// Heading appends a centered title or footer text element.
func Heading(out []byte, value string, at Point, size int64, fill string) []byte {
	var weight uint16 = 500
	if size >= 14 {
		weight = 650
	}
	return Text(out, TextStyle{
		X:      at.X,
		Y:      at.Y,
		Anchor: "middle",
		Size:   size,
		Weight: weight,
		Fill:   fill,
	}, value)
}

// Polygon appends a filled <polygon> element.
func Polygon(out []byte, points []Point, fill string) []byte {
	out = append(out, `<polygon points="`...)
	for i, p := range points {
		if i > 0 {
			out = append(out, ' ')
		}
		out = svgw.AppendI64(out, p.X)
		out = append(out, ',')
		out = svgw.AppendI64(out, p.Y)
	}
	out = append(out, `" fill="`...)
	out = append(out, fill...)
	return append(out, `"/>`...)
}

// ArrowDown appends a downward arrowhead whose tip touches (x, y).
func ArrowDown(out []byte, x, y int64, fill string) []byte {
	pts := [3]Point{{x - 4, y - 7}, {x + 4, y - 7}, {x, y + 1}}
	return Polygon(out, pts[:], fill)
}

// Arrow appends an arrowhead at to, pointing along the segment from from.
func Arrow(out []byte, from, to Point, fill string) []byte {
	x, y := to.X, to.Y
	var pts [3]Point
	switch {
	case from.X == to.X && from.Y <= to.Y:
		pts = [3]Point{{x - 4, y - 7}, {x + 4, y - 7}, {x, y + 1}}
	case from.X == to.X:
		pts = [3]Point{{x - 4, y + 7}, {x + 4, y + 7}, {x, y - 1}}
	case from.X < to.X:
		pts = [3]Point{{x - 7, y - 4}, {x - 7, y + 4}, {x + 1, y}}
	default:
		pts = [3]Point{{x + 7, y - 4}, {x + 7, y + 4}, {x - 1, y}}
	}
	return Polygon(out, pts[:], fill)
}

// Circle appends a filled <circle> element.
func Circle(out []byte, cx, cy, r int64, fill string) []byte {
	out = append(out, `<circle cx="`...)
	out = svgw.AppendI64(out, cx)
	out = append(out, `" cy="`...)
	out = svgw.AppendI64(out, cy)
	out = append(out, `" r="`...)
	out = svgw.AppendI64(out, r)
	out = append(out, `" fill="`...)
	out = append(out, fill...)
	return append(out, `"/>`...)
}

// Outline appends a stroked <path> outline whose path data is written by writeD.
func Outline(out []byte, writeD func([]byte) []byte, fill, stroke string) []byte {
	out = append(out, `<path d="`...)
	out = writeD(out)
	out = append(out, `" fill="`...)
	out = append(out, fill...)
	out = append(out, `" stroke="`...)
	out = append(out, stroke...)
	return append(out, `" stroke-width="2" stroke-linejoin="round"/>`...)
}

// OutlineShadow appends the soft shadow of an outline path.
func OutlineShadow(out []byte, writeD func([]byte) []byte, s *scheme.Scheme) []byte {
	out = append(out, `<path d="`...)
	out = writeD(out)
	out = append(out, `" fill="`...)
	out = append(out, s.Shadow...)
	return append(out, `" fill-opacity="0.12"/>`...)
}

// Ring appends a stroked <circle>, such as an inversion bubble.
func Ring(out []byte, cx, cy, r int64, fill, stroke string) []byte {
	out = append(out, `<circle cx="`...)
	out = svgw.AppendI64(out, cx)
	out = append(out, `" cy="`...)
	out = svgw.AppendI64(out, cy)
	out = append(out, `" r="`...)
	out = svgw.AppendI64(out, r)
	out = append(out, `" fill="`...)
	out = append(out, fill...)
	out = append(out, `" stroke="`...)
	out = append(out, stroke...)
	return append(out, `" stroke-width="2"/>`...)
}

// Wire appends an orthogonal wire <path> through points with corners rounded by up to radius.
func Wire(out []byte, points []Point, radius int64, stroke string) []byte {
	if len(points) < 2 {
		return out
	}
	if len(points) <= 16 {
		var buf [16]Point
		n := simplifyInto(points, buf[:0])
		if len(n) < 2 {
			return out
		}
		return writeWireSimplified(out, n, radius, stroke)
	}
	kept := Simplify(points)
	if len(kept) < 2 {
		return out
	}
	return writeWireSimplified(out, kept, radius, stroke)
}

func writeWireSimplified(out []byte, points []Point, radius int64, stroke string) []byte {
	need := 64 + len(points)*24
	if cap(out)-len(out) < need {
		// Amortize copying across a run of wires when the scene estimate
		// runs short. Retained buffers with enough room need no growth.
		out = slices.Grow(out, max(need, len(out)))
	}
	out = append(out, `<path d="`...)
	out = appendRounded(out, points, radius)
	out = append(out, `" fill="none" stroke="`...)
	out = append(out, stroke...)
	out = append(out, `" stroke-width="`...)
	out = svgw.AppendI64(out, WireWidth)
	return append(out, `" stroke-linejoin="round"/>`...)
}

// Simplify drops repeated points and intermediate collinear points on axis-aligned runs.
func Simplify(points []Point) []Point {
	kept := make([]Point, 0, len(points))
	return simplifyInto(points, kept)
}

func simplifyInto(points []Point, kept []Point) []Point {
	kept = kept[:0]
	for _, p := range points {
		if len(kept) > 0 && kept[len(kept)-1] == p {
			continue
		}
		if len(kept) >= 2 {
			a := kept[len(kept)-2]
			b := kept[len(kept)-1]
			if (a.X == b.X && b.X == p.X) || (a.Y == b.Y && b.Y == p.Y) {
				kept = kept[:len(kept)-1]
			}
		}
		kept = append(kept, p)
	}
	return kept
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func signum64(v int64) int64 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

func appendRounded(out []byte, points []Point, radius int64) []byte {
	last := len(points) - 1
	out = append(out, 'M')
	out = svgw.AppendI64(out, points[0].X)
	out = append(out, ' ')
	out = svgw.AppendI64(out, points[0].Y)
	for i := 1; i < last; i++ {
		px, py := points[i-1].X, points[i-1].Y
		cx, cy := points[i].X, points[i].Y
		nx, ny := points[i+1].X, points[i+1].Y
		before := abs64(cx-px) + abs64(cy-py)
		after := abs64(nx-cx) + abs64(ny-cy)
		roomBefore := before / 2
		if i == 1 {
			roomBefore = before
		}
		roomAfter := after / 2
		if i+1 == last {
			roomAfter = after
		}
		r := max(min(radius, min(roomBefore, roomAfter)), 0)
		ax := cx - signum64(cx-px)*r
		ay := cy - signum64(cy-py)*r
		bx := cx + signum64(nx-cx)*r
		by := cy + signum64(ny-cy)*r
		out = append(out, 'L')
		out = svgw.AppendI64(out, ax)
		out = append(out, ' ')
		out = svgw.AppendI64(out, ay)
		if r > 0 {
			out = append(out, 'Q')
			out = svgw.AppendI64(out, cx)
			out = append(out, ' ')
			out = svgw.AppendI64(out, cy)
			out = append(out, ' ')
			out = svgw.AppendI64(out, bx)
			out = append(out, ' ')
			out = svgw.AppendI64(out, by)
		}
	}
	out = append(out, 'L')
	out = svgw.AppendI64(out, points[last].X)
	out = append(out, ' ')
	out = svgw.AppendI64(out, points[last].Y)
	return out
}

type axisRun struct {
	coord int64
	start int64
	end   int64
}

func cmpAxisRun(a, b axisRun) int {
	if a.coord != b.coord {
		if a.coord < b.coord {
			return -1
		}
		return 1
	}
	if a.start != b.start {
		if a.start < b.start {
			return -1
		}
		return 1
	}
	if a.end != b.end {
		if a.end < b.end {
			return -1
		}
		return 1
	}
	return 0
}

func cmpPoint(a, b Point) int {
	if a.X != b.X {
		if a.X < b.X {
			return -1
		}
		return 1
	}
	if a.Y != b.Y {
		if a.Y < b.Y {
			return -1
		}
		return 1
	}
	return 0
}

func mergeRuns(runs []axisRun) []axisRun {
	slices.SortFunc(runs, cmpAxisRun)
	merged := runs[:0]
	for _, run := range runs {
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			if last.coord == run.coord && run.start <= last.end {
				if run.end > last.end {
					last.end = run.end
				}
				continue
			}
		}
		merged = append(merged, run)
	}
	return merged
}

// Junctions returns all points where one net branches (three or more arms meet).
func Junctions(paths [][]Point) []Point {
	var flatBuf [16]axisRun
	var tallBuf [16]axisRun
	var scratchBuf [16]Point
	flat := flatBuf[:0]
	tall := tallBuf[:0]
	scratch := scratchBuf[:0]
	for _, path := range paths {
		scratch = simplifyInto(path, scratch)
		for i := 0; i+1 < len(scratch); i++ {
			a, b := scratch[i], scratch[i+1]
			if a.Y == b.Y {
				flat = append(flat, axisRun{a.Y, min(a.X, b.X), max(a.X, b.X)})
			} else if a.X == b.X {
				tall = append(tall, axisRun{a.X, min(a.Y, b.Y), max(a.Y, b.Y)})
			}
		}
	}
	if len(flat) == 0 && len(tall) == 0 {
		return nil
	}
	flat = mergeRuns(flat)
	tall = mergeRuns(tall)
	var candBuf [32]Point
	candidates := candBuf[:0]
	if need := (len(flat) + len(tall)) * 2; need > len(candBuf) {
		candidates = make([]Point, 0, need)
	}
	for _, r := range flat {
		candidates = append(candidates, Point{r.start, r.coord}, Point{r.end, r.coord})
	}
	for _, r := range tall {
		candidates = append(candidates, Point{r.coord, r.start}, Point{r.coord, r.end})
	}
	slices.SortFunc(candidates, cmpPoint)
	candidates = slices.Compact(candidates)

	var dots []Point
	for _, p := range candidates {
		if junctionArms(flat, tall, p) >= 3 {
			dots = append(dots, p)
		}
	}
	return dots
}

func junctionArms(flat, tall []axisRun, p Point) int {
	count := 0
	lo, hi := 0, len(flat)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		r := flat[mid]
		if r.coord < p.Y || (r.coord == p.Y && r.end < p.X) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(flat) {
		r := flat[lo]
		if r.coord == p.Y && r.start <= p.X && p.X <= r.end {
			if p.X == r.start || p.X == r.end {
				count++
			} else {
				count += 2
			}
		}
	}

	lo, hi = 0, len(tall)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		r := tall[mid]
		if r.coord < p.X || (r.coord == p.X && r.end < p.Y) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(tall) {
		r := tall[lo]
		if r.coord == p.X && r.start <= p.Y && p.Y <= r.end {
			if p.Y == r.start || p.Y == r.end {
				count++
			} else {
				count += 2
			}
		}
	}
	return count
}

// Snap rounds n (clamped to >= 0) outward to a multiple of 4px.
func Snap(n int64) int64 {
	return (max(n, 0) + 3) &^ 3
}

// Measure returns the ceiling pixel advance of value at size, with room for bold weight.
func Measure(value string, size float64, bold bool) int64 {
	w := width.TextWidth(value, size)
	if bold {
		w *= 1.06
	}
	return int64(math.Ceil(w))
}
